package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

const (
	// adminPurpose marks a token that only works on the admin routes.
	adminPurpose  = "admin"
	adminTokenExp = 8 * time.Hour
)

type adminKey string

const adminSessionCtx adminKey = "adminSession"

type AdminLoginPayload struct {
	Email    string `json:"email" validate:"required,email,max=255" example:"admin@example.com"`
	Password string `json:"password" validate:"required,max=200"`
}

type AdminLoginResponse struct {
	Token     string `json:"token"`
	ExpiresAt string `json:"expires_at"`
}

// adminLoginHandler godoc
//
//	@Summary		Admin login
//	@Description	Uses ADMIN_EMAIL and ADMIN_PASSWORD from .env. This is separate from user accounts.
//	@Tags			Admin
//	@Accept			json
//	@Produce		json
//	@Param			payload	body	AdminLoginPayload	true	"Admin email and password"
//	@Success		200	{object}	AdminLoginResponse
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		429	{object}	error	"Too many attempts"
//	@Failure		503	{object}	error	"Admin login is not set up"
//	@Failure		500	{object}	error
//	@Router			/admin/login [post]
func (app *application) adminLoginHandler(w http.ResponseWriter, r *http.Request) {
	if app.config.admin.email == "" {
		writeJSONError(w, http.StatusServiceUnavailable, "admin login is not set up")
		return
	}

	// Stops someone guessing the password again and again
	if allow, retryAfter := app.adminLoginLimiter.Allow(clientIP(r)); !allow {
		app.rateLimitExceededResponse(w, r, retryAfter.String())
		return
	}

	var payload AdminLoginPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	ctx := r.Context()
	entry := store.AuditEntry{AdminEmail: app.config.admin.email, IP: clientIP(r)}

	// Check both every time, so the answer doesn't show which one was wrong
	emailOK := sameText(strings.ToLower(payload.Email), strings.ToLower(app.config.admin.email))
	passwordOK := sameText(payload.Password, app.config.admin.password)
	if !emailOK || !passwordOK {
		entry.Action = "admin.login_failed"
		if err := app.store.Admin.Log(ctx, entry); err != nil {
			app.logger.Errorw("error saving audit log", "error", err)
		}
		app.invalidCredentialsResponse(w, r, errors.New("wrong admin email or password"))
		return
	}

	sessionID := uuid.New().String()
	now := time.Now()
	expiresAt := now.Add(adminTokenExp)

	entry.Action = "admin.login"
	if err := app.store.Admin.CreateSession(ctx, sessionID, adminTokenExp, entry); err != nil {
		app.internalServerError(w, r, err)
		return
	}

	token, err := app.authenticator.GenerateToken(jwt.MapClaims{
		"purpose": adminPurpose,
		"jti":     sessionID,
		"exp":     expiresAt.Unix(),
		"iat":     now.Unix(),
		"nbf":     now.Unix(),
		"iss":     app.config.auth.token.iss,
		"aud":     app.config.auth.token.iss,
	})
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	if err := app.jsonResponse(w, http.StatusOK, AdminLoginResponse{Token: token, ExpiresAt: expiresAt.UTC().Format(time.RFC3339)}); err != nil {
		app.internalServerError(w, r, err)
	}
}

// adminLogoutHandler godoc
//
//	@Summary		Admin logout
//	@Description	The admin token stops working straight away
//	@Tags			Admin
//	@Success		204	"Logged out"
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		AdminAuth
//	@Router			/admin/logout [post]
func (app *application) adminLogoutHandler(w http.ResponseWriter, r *http.Request) {
	sessionID, _ := r.Context().Value(adminSessionCtx).(string)

	if err := app.store.Admin.DeleteSession(r.Context(), sessionID, app.audit(r, "admin.logout", "", "", nil)); err != nil {
		app.internalServerError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// AdminMiddleware only lets admin tokens through. A normal user's token is refused,
// and an admin token is refused everywhere else.
func (app *application) AdminMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !found {
			app.unauthorizedErrorResponse(w, r, errors.New("admin token is missing"))
			return
		}

		jwtToken, err := app.authenticator.ValidateToken(token)
		if err != nil {
			app.unauthorizedErrorResponse(w, r, err)
			return
		}

		claims, _ := jwtToken.Claims.(jwt.MapClaims)
		sessionID, _ := claims["jti"].(string)
		if claims["purpose"] != adminPurpose || sessionID == "" || app.config.admin.email == "" {
			app.unauthorizedErrorResponse(w, r, errors.New("not an admin token"))
			return
		}

		// Changing ADMIN_EMAIL also ends the old admin's sessions
		valid, err := app.store.Admin.IsSessionValid(r.Context(), sessionID, app.config.admin.email)
		if err != nil {
			app.internalServerError(w, r, err)
			return
		}
		if !valid {
			app.unauthorizedErrorResponse(w, r, errors.New("admin session has ended"))
			return
		}

		ctx := context.WithValue(r.Context(), adminSessionCtx, sessionID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// audit describes what the admin is doing, for the audit log.
func (app *application) audit(r *http.Request, action, targetType, targetID string, details map[string]any) store.AuditEntry {
	return store.AuditEntry{
		AdminEmail: app.config.admin.email,
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		Details:    details,
		IP:         clientIP(r),
	}
}

// readID reads a number from the URL. It sends the 400 itself if it isn't one.
func (app *application) readID(w http.ResponseWriter, r *http.Request, param, label string) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, param), 10, 64)
	if err != nil {
		app.badRequestResponse(w, r, errors.New(label+" ID must be a number"))
		return 0, false
	}

	return id, true
}

// readChoice reads a filter like ?status=. Empty means no filter.
func (app *application) readChoice(w http.ResponseWriter, r *http.Request, name string, choices ...string) (string, bool) {
	value := r.URL.Query().Get(name)
	if value == "" {
		return "", true
	}

	for _, choice := range choices {
		if value == choice {
			return value, true
		}
	}

	app.badRequestResponse(w, r, errors.New(name+" must be one of: "+strings.Join(choices, ", ")))
	return "", false
}

// sameText compares two secrets in the same time however much of them matches,
// so the response time gives nothing away.
func sameText(a, b string) bool {
	hashA, hashB := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(hashA[:], hashB[:]) == 1
}

// clientIP returns the address without the port.
func clientIP(r *http.Request) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr // there was no port
	}

	return ip
}
