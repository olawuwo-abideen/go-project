package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/mailer"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

const passwordResetExp = 30 * time.Minute

type EmailPayload struct {
	Email string `json:"email" validate:"required,email,max=255" example:"john@example.com"`
}

type VerifyEmailPayload struct {
	Token string `json:"token" validate:"required,max=100"`
}

type ResetPasswordPayload struct {
	Token    string `json:"token" validate:"required,max=100"`
	Password string `json:"password" validate:"required,min=8,max=72" example:"newpassword123"`
}

// logoutHandler godoc
//
//	@Summary		Log out
//	@Description	Logs out the current device. Its token stops working straight away.
//	@Tags			Auth
//	@Success		204	"Logged out"
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/auth/logout [post]
func (app *application) logoutHandler(w http.ResponseWriter, r *http.Request) {
	sessionID, _ := r.Context().Value(sessionCtx).(string)

	if err := app.store.Sessions.Delete(r.Context(), sessionID); err != nil {
		app.internalServerError(w, r, err)
		return
	}
	app.chatHub.StopSession(getUserFromContext(r).ID, sessionID)

	w.WriteHeader(http.StatusNoContent)
}

// verifyEmailHandler godoc
//
//	@Summary		Verify an email address
//	@Description	Activates an account using the token from the verification email
//	@Tags			Auth
//	@Accept			json
//	@Produce		json
//	@Param			payload	body		VerifyEmailPayload	true	"Token from the email"
//	@Success		200		{object}	map[string]string
//	@Failure		400		{object}	error
//	@Failure		500		{object}	error
//	@Router			/auth/verify-email [post]
func (app *application) verifyEmailHandler(w http.ResponseWriter, r *http.Request) {
	var payload VerifyEmailPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	err := app.store.Users.Activate(r.Context(), payload.Token)
	if errors.Is(err, store.ErrNotFound) {
		app.badRequestResponse(w, r, errors.New("invalid or expired token"))
		return
	}
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	app.sendMessage(w, r, "email verified, you can now log in")
}

// resendVerificationEmailHandler godoc
//
//	@Summary		Resend the verification email
//	@Description	Sends a new verification email. The answer is the same whether or not the account exists.
//	@Tags			Auth
//	@Accept			json
//	@Produce		json
//	@Param			payload	body		EmailPayload	true	"Email address"
//	@Success		200		{object}	map[string]string
//	@Failure		400		{object}	error
//	@Failure		500		{object}	error
//	@Router			/auth/resend-verification-email [post]
func (app *application) resendVerificationEmailHandler(w http.ResponseWriter, r *http.Request) {
	var payload EmailPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	token, hashedToken := newEmailToken()

	user, err := app.store.Users.RenewInvitation(r.Context(), payload.Email, hashedToken, app.config.mail.exp)
	switch {
	case err == nil:
		app.sendEmailInBackground(mailer.UserWelcomeTemplate, user, struct {
			Username      string
			ActivationURL string
		}{
			Username:      user.Username,
			ActivationURL: fmt.Sprintf("%s/confirm/%s", app.config.frontendURL, token),
		})
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrTooSoon):
		app.logger.Infow("verification email not sent", "reason", err.Error())
	default:
		app.internalServerError(w, r, err)
		return
	}

	app.sendMessage(w, r, "if that account needs verifying, we've sent an email")
}

// forgetPasswordHandler godoc
//
//	@Summary		Ask for a password reset
//	@Description	Sends a password reset email. The answer is the same whether or not the account exists.
//	@Tags			Auth
//	@Accept			json
//	@Produce		json
//	@Param			payload	body		EmailPayload	true	"Email address"
//	@Success		200		{object}	map[string]string
//	@Failure		400		{object}	error
//	@Failure		500		{object}	error
//	@Router			/auth/forget-password [post]
func (app *application) forgetPasswordHandler(w http.ResponseWriter, r *http.Request) {
	var payload EmailPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	token, hashedToken := newEmailToken()

	user, err := app.store.Users.CreatePasswordReset(r.Context(), payload.Email, hashedToken, passwordResetExp)
	switch {
	case err == nil:
		app.sendEmailInBackground(mailer.PasswordResetTemplate, user, struct {
			Username string
			ResetURL string
		}{
			Username: user.Username,
			ResetURL: fmt.Sprintf("%s/reset-password/%s", app.config.frontendURL, token),
		})
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrTooSoon):
		app.logger.Infow("password reset email not sent", "reason", err.Error())
	default:
		app.internalServerError(w, r, err)
		return
	}

	app.sendMessage(w, r, "if that account exists, we've sent an email")
}

// resetPasswordHandler godoc
//
//	@Summary		Reset a password
//	@Description	Sets a new password using the token from the email, and logs out every device
//	@Tags			Auth
//	@Accept			json
//	@Produce		json
//	@Param			payload	body		ResetPasswordPayload	true	"Token and new password"
//	@Success		200		{object}	map[string]string
//	@Failure		400		{object}	error
//	@Failure		500		{object}	error
//	@Router			/auth/reset-password [post]
func (app *application) resetPasswordHandler(w http.ResponseWriter, r *http.Request) {
	var payload ResetPasswordPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	err := app.store.Users.ResetPassword(r.Context(), payload.Token, payload.Password)
	if errors.Is(err, store.ErrNotFound) {
		app.badRequestResponse(w, r, errors.New("invalid or expired token"))
		return
	}
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	app.sendMessage(w, r, "password changed, please log in again")
}

// newEmailToken returns the token for the email and the hashed copy for the database.
func newEmailToken() (token, hashedToken string) {
	token = uuid.New().String()
	hash := sha256.Sum256([]byte(token))

	return token, hex.EncodeToString(hash[:])
}

// readAndValidate reads the JSON body and checks it. It sends the 400 itself if something is wrong.
func (app *application) readAndValidate(w http.ResponseWriter, r *http.Request, payload any) bool {
	if err := readJSON(w, r, payload); err != nil {
		app.badRequestResponse(w, r, err)
		return false
	}

	if err := Validate.Struct(payload); err != nil {
		app.badRequestResponse(w, r, err)
		return false
	}

	return true
}

func (app *application) sendMessage(w http.ResponseWriter, r *http.Request, message string) {
	if err := app.jsonResponse(w, http.StatusOK, map[string]string{"message": message}); err != nil {
		app.internalServerError(w, r, err)
	}
}

// sendEmailInBackground lets us answer straight away, so the response time
// doesn't reveal whether the account exists.
func (app *application) sendEmailInBackground(template string, user *store.User, data any) {
	go func() {
		defer func() {
			if err := recover(); err != nil {
				app.logger.Errorw("panic while sending email", "error", err)
			}
		}()

		isSandbox := app.config.env != "production"
		if _, err := app.mailer.Send(template, user.Username, user.Email, data, isSandbox); err != nil {
			app.logger.Errorw("error sending email", "template", template, "error", err)
		}
	}()
}
