package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"image/png"
	"net/http"
	"time"

	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
)

type EnableTwoFactorPayload struct {
	Password string `json:"password" validate:"required,max=72" example:"password123"`
}

type ConfirmTwoFactorPayload struct {
	Code string `json:"code" validate:"required,len=6,numeric" example:"123456"`
}

type DisableTwoFactorPayload struct {
	Password string `json:"password" validate:"required,max=72" example:"password123"`
	Code     string `json:"code" validate:"required,len=6,numeric" example:"123456"`
}

type EnableTwoFactorResponse struct {
	Message string `json:"message"`
	Secret  string `json:"secret"`
	QRCode  string `json:"qr_code"`
}

// enableTwoFactorHandler godoc
//
//	@Summary		Turn on 2FA
//	@Description	Step 1 of 2. Returns a QR code to scan with an authenticator app. 2FA is not on yet.
//	@Tags			Profile
//	@Accept			json
//	@Produce		json
//	@Param			payload	body		EnableTwoFactorPayload	true	"Your password"
//	@Success		200		{object}	EnableTwoFactorResponse
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		403		{object}	error	"Wrong password"
//	@Failure		409		{object}	error	"2FA is already on"
//	@Failure		500		{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/me/enable-2fa [post]
func (app *application) enableTwoFactorHandler(w http.ResponseWriter, r *http.Request) {
	var payload EnableTwoFactorPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	user := getUserFromContext(r)
	if !app.checkPassword(w, r, user, payload.Password) {
		return
	}

	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      app.config.auth.token.iss,
		AccountName: user.Email,
	})
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	err = app.store.TwoFactor.SaveSecret(r.Context(), user.ID, key.Secret())
	if errors.Is(err, store.ErrConflict) {
		writeJSONError(w, http.StatusConflict, "2FA is already on")
		return
	}
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	qrCode, err := qrCodeDataURL(key)
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	res := EnableTwoFactorResponse{
		Message: "scan the QR code with an authenticator app, then send the 6-digit code to confirm-2fa",
		Secret:  key.Secret(),
		QRCode:  qrCode,
	}
	if err := app.jsonResponse(w, http.StatusOK, res); err != nil {
		app.internalServerError(w, r, err)
	}
}

// confirmTwoFactorHandler godoc
//
//	@Summary		Confirm 2FA
//	@Description	Step 2 of 2. Turns 2FA on once the authenticator app shows the right code.
//	@Tags			Profile
//	@Accept			json
//	@Produce		json
//	@Param			payload	body		ConfirmTwoFactorPayload	true	"Code from the authenticator app"
//	@Success		200		{object}	map[string]string
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		409		{object}	error	"2FA is already on"
//	@Failure		429		{object}	error	"Too many wrong codes"
//	@Failure		500		{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/me/confirm-2fa [post]
func (app *application) confirmTwoFactorHandler(w http.ResponseWriter, r *http.Request) {
	var payload ConfirmTwoFactorPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	ctx := r.Context()
	user := getUserFromContext(r)

	if err := app.checkTwoFactorCode(ctx, user.ID, payload.Code); err != nil {
		app.twoFactorErrorResponse(w, r, err, http.StatusBadRequest)
		return
	}

	err := app.store.TwoFactor.Enable(ctx, user.ID)
	if errors.Is(err, store.ErrConflict) {
		writeJSONError(w, http.StatusConflict, "2FA is already on")
		return
	}
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	app.sendMessage(w, r, "2FA is on, you'll need a code each time you log in")
}

// disableTwoFactorHandler godoc
//
//	@Summary		Turn off 2FA
//	@Description	Needs both the password and a code from the authenticator app
//	@Tags			Profile
//	@Accept			json
//	@Produce		json
//	@Param			payload	body		DisableTwoFactorPayload	true	"Password and code"
//	@Success		200		{object}	map[string]string
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		403		{object}	error	"Wrong password"
//	@Failure		409		{object}	error	"2FA is not on"
//	@Failure		429		{object}	error	"Too many wrong codes"
//	@Failure		500		{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/me/disable-2fa [post]
func (app *application) disableTwoFactorHandler(w http.ResponseWriter, r *http.Request) {
	var payload DisableTwoFactorPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	ctx := r.Context()
	user := getUserFromContext(r)

	enabled, err := app.store.TwoFactor.IsEnabled(ctx, user.ID)
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}
	if !enabled {
		writeJSONError(w, http.StatusConflict, "2FA is not on")
		return
	}

	if !app.checkPassword(w, r, user, payload.Password) {
		return
	}

	if err := app.checkTwoFactorCode(ctx, user.ID, payload.Code); err != nil {
		app.twoFactorErrorResponse(w, r, err, http.StatusBadRequest)
		return
	}

	if err := app.store.TwoFactor.Disable(ctx, user.ID); err != nil {
		app.internalServerError(w, r, err)
		return
	}

	app.sendMessage(w, r, "2FA is off")
}

// checkPassword asks the database for the user again, because the cached copy has no password.
func (app *application) checkPassword(w http.ResponseWriter, r *http.Request, user *store.User, password string) bool {
	fresh, err := app.store.Users.GetByEmail(r.Context(), user.Email)
	if err != nil {
		app.internalServerError(w, r, err)
		return false
	}

	if err := fresh.Password.Compare(password); err != nil {
		writeJSONError(w, http.StatusForbidden, "wrong password")
		return false
	}

	return true
}

// checkTwoFactorCode returns nil if the code is right and hasn't been used before.
func (app *application) checkTwoFactorCode(ctx context.Context, userID int64, code string) error {
	secret, err := app.store.TwoFactor.StartAttempt(ctx, userID)
	if err != nil {
		return err
	}
	if secret == "" {
		return store.ErrInvalidCode
	}

	step, ok := matchTOTP(secret, code, time.Now())
	if !ok {
		return store.ErrInvalidCode
	}

	return app.store.TwoFactor.FinishAttempt(ctx, userID, step)
}

func (app *application) twoFactorErrorResponse(w http.ResponseWriter, r *http.Request, err error, wrongCodeStatus int) {
	switch {
	case errors.Is(err, store.ErrInvalidCode):
		writeJSONError(w, wrongCodeStatus, "invalid 2FA code")
	case errors.Is(err, store.ErrTwoFactorLocked):
		writeJSONError(w, http.StatusTooManyRequests, err.Error())
	default:
		app.internalServerError(w, r, err)
	}
}

// matchTOTP compares the code with the one for now, and the ones just before and
// after in case the phone's clock is a little wrong. It returns the matching step.
func matchTOTP(secret, code string, now time.Time) (int64, bool) {
	const period = 30

	for _, offset := range []int64{0, -1, 1} {
		step := now.Unix()/period + offset

		want, err := totp.GenerateCode(secret, time.Unix(step*period, 0))
		if err != nil {
			return 0, false
		}

		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return step, true
		}
	}

	return 0, false
}

// qrCodeDataURL returns the QR code as text that an <img> tag can show directly.
func qrCodeDataURL(key *otp.Key) (string, error) {
	img, err := key.Image(256, 256)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return "", err
	}

	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}
