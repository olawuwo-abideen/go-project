package main

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	// twoFactorPurpose marks a token that can only be used on /auth/verify-otp.
	twoFactorPurpose  = "verify-otp"
	twoFactorTokenExp = 5 * time.Minute
)

type VerifyOTPPayload struct {
	TwoFactorToken string `json:"two_factor_token" validate:"required"`
	Code           string `json:"code" validate:"required,len=6,numeric" example:"123456"`
}

// verifyOTPHandler godoc
//
//	@Summary		Finish logging in with 2FA
//	@Description	Step 2 of login when 2FA is on. Send the two_factor_token from login and the code from the authenticator app.
//	@Tags			Auth
//	@Accept			json
//	@Produce		json
//	@Param			payload	body		VerifyOTPPayload	true	"Token from login, and the 6-digit code"
//	@Success		201		{object}	LoginResponse
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error	"Wrong code, or the token has expired"
//	@Failure		429		{object}	error	"Too many wrong codes"
//	@Failure		500		{object}	error
//	@Router			/auth/verify-otp [post]
func (app *application) verifyOTPHandler(w http.ResponseWriter, r *http.Request) {
	var payload VerifyOTPPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	userID, err := app.readTwoFactorToken(payload.TwoFactorToken)
	if err != nil {
		app.logger.Infow("two-factor token refused", "reason", err.Error())
		writeJSONError(w, http.StatusUnauthorized, "please log in again")
		return
	}

	if err := app.checkTwoFactorCode(r.Context(), userID, payload.Code); err != nil {
		app.twoFactorErrorResponse(w, r, err, http.StatusUnauthorized)
		return
	}

	app.finishLogin(w, r, userID)
}

// newTwoFactorToken proves the password was right. It has no session ID (jti),
// so AuthTokenMiddleware refuses it and it can't be used to log in by itself.
func (app *application) newTwoFactorToken(userID int64) (string, error) {
	now := time.Now()

	return app.authenticator.GenerateToken(jwt.MapClaims{
		"purpose": twoFactorPurpose,
		"sub":     userID,
		"exp":     now.Add(twoFactorTokenExp).Unix(),
		"iat":     now.Unix(),
		"nbf":     now.Unix(),
		"iss":     app.config.auth.token.iss,
		"aud":     app.config.auth.token.iss,
	})
}

// readTwoFactorToken checks the token and returns the user it belongs to.
func (app *application) readTwoFactorToken(token string) (int64, error) {
	jwtToken, err := app.authenticator.ValidateToken(token)
	if err != nil {
		return 0, err
	}

	claims, _ := jwtToken.Claims.(jwt.MapClaims)
	if claims["purpose"] != twoFactorPurpose {
		return 0, errors.New("not a two-factor token")
	}

	return strconv.ParseInt(fmt.Sprintf("%.f", claims["sub"]), 10, 64)
}
