package main

import (
	"fmt"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/mailer"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

type RegisterUserPayload struct {
	FirstName string `json:"firstname" validate:"required,max=100" example:"John"`
	LastName  string `json:"lastname" validate:"required,max=100" example:"Doe"`
	Username  string `json:"username" validate:"required,max=100" example:"johndoe"`
	Email     string `json:"email" validate:"required,email,max=255" example:"john@example.com"`
	Password  string `json:"password" validate:"required,min=8,max=72" example:"password123"`
	Bio       string `json:"bio" validate:"max=500" example:"Backend developer"`
	DOB       string `json:"dob" validate:"required" example:"2000-01-31"`
}

// registerUserHandler godoc
//
//	@Summary		Registers a user
//	@Description	Registers a user
//	@Tags			Auth
//	@Accept			json
//	@Produce		json
//	@Param			payload	body		RegisterUserPayload	true	"User credentials"
//	@Success		201		{object}	store.User			"User registered"
//	@Failure		400		{object}	error
//	@Failure		500		{object}	error
//	@Router			/auth/signup [post]
func (app *application) registerUserHandler(w http.ResponseWriter, r *http.Request) {
	var payload RegisterUserPayload
	if err := readJSON(w, r, &payload); err != nil {
		app.badRequestResponse(w, r, err)
		return
	}

	if err := Validate.Struct(payload); err != nil {
		app.badRequestResponse(w, r, err)
		return
	}

	// dob must be a real date in the past
	if dob, err := time.Parse(time.DateOnly, payload.DOB); err != nil || dob.After(time.Now()) {
		app.badRequestResponse(w, r, fmt.Errorf("dob must be a past date like 2000-01-31"))
		return
	}

	user := &store.User{
		FirstName: payload.FirstName,
		LastName:  payload.LastName,
		Username:  payload.Username,
		Email:     payload.Email,
		Bio:       payload.Bio,
		DOB:       payload.DOB,
		Role: store.Role{
			Name: "user",
		},
	}

	// hash the user password
	if err := user.Password.Set(payload.Password); err != nil {
		app.internalServerError(w, r, err)
		return
	}

	ctx := r.Context()

	// save the hashed token, but put the plain one in the email
	plainToken, hashToken := newEmailToken()

	err := app.store.Users.CreateAndInvite(ctx, user, hashToken, app.config.mail.exp)
	if err != nil {
		switch err {
		case store.ErrDuplicateEmail:
			app.badRequestResponse(w, r, err)
		case store.ErrDuplicateUsername:
			app.badRequestResponse(w, r, err)
		default:
			app.internalServerError(w, r, err)
		}
		return
	}

	activationURL := fmt.Sprintf("%s/confirm/%s", app.config.frontendURL, plainToken)

	isProdEnv := app.config.env == "production"
	vars := struct {
		Username      string
		ActivationURL string
	}{
		Username:      user.Username,
		ActivationURL: activationURL,
	}

	// send mail
	status, err := app.mailer.Send(mailer.UserWelcomeTemplate, user.Username, user.Email, vars, !isProdEnv)
	if err != nil {
		app.logger.Errorw("error sending welcome email", "error", err)

		// rollback user creation if email fails (SAGA pattern)
		if err := app.store.Users.Delete(ctx, user.ID); err != nil {
			app.logger.Errorw("error deleting user", "error", err)
		}

		app.internalServerError(w, r, err)
		return
	}

	app.logger.Infow("Email sent", "status code", status)

	if err := app.jsonResponse(w, http.StatusCreated, user); err != nil {
		app.internalServerError(w, r, err)
	}
}

type CreateUserTokenPayload struct {
	Email    string `json:"email" validate:"required,email,max=255" example:"john@example.com"`
	Password string `json:"password" validate:"required,min=3,max=72" example:"password123"`
}

// LoginResponse has either a token (you are logged in) or, when 2FA is on,
// a two_factor_token to send to /auth/verify-otp with the code.
type LoginResponse struct {
	TwoFactorRequired bool   `json:"two_factor_required"`
	Token             string `json:"token,omitempty"`
	TwoFactorToken    string `json:"two_factor_token,omitempty"`
}

// createTokenHandler godoc
//
//	@Summary		User login
//	@Description	Returns a token. If 2FA is on, it returns a two_factor_token instead: send that to /auth/verify-otp with the code.
//	@Tags			Auth
//	@Accept			json
//	@Produce		json
//	@Param			payload	body		CreateUserTokenPayload	true	"User credentials"
//	@Success		200		{object}	LoginResponse			"2FA code needed"
//	@Success		201		{object}	LoginResponse			"Logged in"
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		403		{object}	error	"Suspended or banned"
//	@Failure		500		{object}	error
//	@Router			/auth/login [post]
func (app *application) createTokenHandler(w http.ResponseWriter, r *http.Request) {
	var payload CreateUserTokenPayload
	if err := readJSON(w, r, &payload); err != nil {
		app.badRequestResponse(w, r, err)
		return
	}

	if err := Validate.Struct(payload); err != nil {
		app.badRequestResponse(w, r, err)
		return
	}

	user, err := app.store.Users.GetByEmail(r.Context(), payload.Email)
	if err != nil {
		switch err {
		case store.ErrNotFound:
			app.invalidCredentialsResponse(w, r, err)
		default:
			app.internalServerError(w, r, err)
		}
		return
	}

	if err := user.Password.Compare(payload.Password); err != nil {
		app.invalidCredentialsResponse(w, r, err)
		return
	}

	twoFactorOn, err := app.store.TwoFactor.IsEnabled(r.Context(), user.ID)
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	// without 2FA, the password is enough
	if !twoFactorOn {
		app.finishLogin(w, r, user.ID)
		return
	}

	// with 2FA, the user isn't logged in until /auth/verify-otp
	twoFactorToken, err := app.newTwoFactorToken(user.ID)
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	res := LoginResponse{TwoFactorRequired: true, TwoFactorToken: twoFactorToken}
	if err := app.jsonResponse(w, http.StatusOK, res); err != nil {
		app.internalServerError(w, r, err)
	}
}

// finishLogin starts a session and sends the login token.
func (app *application) finishLogin(w http.ResponseWriter, r *http.Request, userID int64) {
	if !app.checkAccountStatus(w, r, userID) {
		return
	}

	// save the login, so it can be ended by logout or a password reset
	sessionID := uuid.New().String()
	if err := app.store.Sessions.Create(r.Context(), sessionID, userID, app.config.auth.token.exp); err != nil {
		app.internalServerError(w, r, err)
		return
	}

	claims := jwt.MapClaims{
		"jti": sessionID,
		"sub": userID,
		"exp": time.Now().Add(app.config.auth.token.exp).Unix(),
		"iat": time.Now().Unix(),
		"nbf": time.Now().Unix(),
		"iss": app.config.auth.token.iss,
		"aud": app.config.auth.token.iss,
	}

	token, err := app.authenticator.GenerateToken(claims)
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	if err := app.jsonResponse(w, http.StatusCreated, LoginResponse{Token: token}); err != nil {
		app.internalServerError(w, r, err)
	}
}
