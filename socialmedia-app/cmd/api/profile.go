package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/mailer"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

const (
	maxImageBytes   = 5 << 20 // 5 MB
	deletionCodeExp = 10 * time.Minute
)

// imageTypes lists the images we accept, and the file ending for each one.
var imageTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
}

// ProfileResponse is the logged-in user's own profile.
type ProfileResponse struct {
	ID               int64  `json:"id"`
	UUID             string `json:"uuid"`
	Username         string `json:"username"`
	Email            string `json:"email"`
	FirstName        string `json:"firstname"`
	LastName         string `json:"lastname"`
	Bio              string `json:"bio"`
	DOB              string `json:"dob"`
	ProfileImageURL  string `json:"profile_image_url"`
	TwoFactorEnabled bool   `json:"two_factor_enabled"`
	IsPrivate        bool   `json:"is_private"`
	CreatedAt        string `json:"created_at"`
	UpdatedAt        string `json:"updated_at"`
}

// PublicProfileResponse is what other users can see. It leaves out private details.
type PublicProfileResponse struct {
	ID              int64  `json:"id"`
	UUID            string `json:"uuid"`
	Username        string `json:"username"`
	FirstName       string `json:"firstname"`
	LastName        string `json:"lastname"`
	Bio             string `json:"bio"`
	ProfileImageURL string `json:"profile_image_url"`
	IsPrivate       bool   `json:"is_private"`
	FollowStatus    string `json:"follow_status"` // none, requested or following
	CreatedAt       string `json:"created_at"`
}

type UpdateProfilePayload struct {
	Username  *string `json:"username" validate:"omitempty,min=1,max=100" example:"johndoe"`
	FirstName *string `json:"firstname" validate:"omitempty,min=1,max=100" example:"John"`
	LastName  *string `json:"lastname" validate:"omitempty,min=1,max=100" example:"Doe"`
	Bio       *string `json:"bio" validate:"omitempty,max=500" example:"Go developer"`
	DOB       *string `json:"dob" example:"2000-01-31"`
}

type DeleteAccountPayload struct {
	Code string `json:"code" validate:"required,len=6,numeric" example:"123456"`
}

// getCurrentUserProfileHandler godoc
//
//	@Summary		Get my profile
//	@Description	Returns the profile of the logged-in user
//	@Tags			Profile
//	@Produce		json
//	@Success		200	{object}	ProfileResponse
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/me [get]
func (app *application) getCurrentUserProfileHandler(w http.ResponseWriter, r *http.Request) {
	app.sendCurrentProfile(w, r)
}

// updateCurrentUserProfileHandler godoc
//
//	@Summary		Update my profile
//	@Description	Changes only the fields you send
//	@Tags			Profile
//	@Accept			json
//	@Produce		json
//	@Param			payload	body		UpdateProfilePayload	true	"Fields to change"
//	@Success		200		{object}	ProfileResponse
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		409		{object}	error	"Username already taken"
//	@Failure		500		{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/me [patch]
func (app *application) updateCurrentUserProfileHandler(w http.ResponseWriter, r *http.Request) {
	var payload UpdateProfilePayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	if payload.DOB != nil {
		if dob, err := time.Parse(time.DateOnly, *payload.DOB); err != nil || dob.After(time.Now()) {
			app.badRequestResponse(w, r, errors.New("dob must be a past date like 2000-01-31"))
			return
		}
	}

	ctx := r.Context()
	user := getUserFromContext(r)

	err := app.store.Profiles.Update(ctx, user.ID, store.ProfileUpdate{
		Username:  payload.Username,
		FirstName: payload.FirstName,
		LastName:  payload.LastName,
		Bio:       payload.Bio,
		DOB:       payload.DOB,
	})
	if errors.Is(err, store.ErrDuplicateUsername) {
		app.conflictResponse(w, r, err)
		return
	}
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	app.clearUserCache(ctx, user.ID)
	app.sendCurrentProfile(w, r)
}

// updateProfileImageHandler godoc
//
//	@Summary		Update my profile image
//	@Description	Uploads a JPEG, PNG or WebP image of up to 5 MB and replaces the old one
//	@Tags			Profile
//	@Accept			multipart/form-data
//	@Produce		json
//	@Param			image	formData	file	true	"Profile image"
//	@Success		200		{object}	ProfileResponse
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		500		{object}	error
//	@Failure		503		{object}	error	"S3 is not set up"
//	@Security		ApiKeyAuth
//	@Router			/users/me/profile-image [put]
func (app *application) updateProfileImageHandler(w http.ResponseWriter, r *http.Request) {
	if app.images == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "image storage is not set up")
		return
	}

	// Give slow connections more time than a normal request
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(50 * time.Second))
	_ = rc.SetWriteDeadline(time.Now().Add(time.Minute))

	data, contentType, err := readImage(w, r)
	if err != nil {
		app.badRequestResponse(w, r, err)
		return
	}

	ctx := r.Context()
	user := getUserFromContext(r)

	// A new name every time, so phones and browsers never show an old cached image
	key := fmt.Sprintf("profile-images/%d/%s%s", user.ID, uuid.New().String(), imageTypes[contentType])

	if err := app.images.Upload(ctx, key, contentType, data); err != nil {
		app.internalServerError(w, r, err)
		return
	}

	oldKey, err := app.store.Profiles.SetImage(ctx, user.ID, key)
	if err != nil {
		app.deleteImage(ctx, key)
		app.internalServerError(w, r, err)
		return
	}

	app.deleteImage(ctx, oldKey)
	app.clearUserCache(ctx, user.ID)
	app.sendCurrentProfile(w, r)
}

// requestAccountDeletionHandler godoc
//
//	@Summary		Ask to delete my account
//	@Description	Step 1 of 2. Emails a 6-digit code. Nothing is deleted yet.
//	@Tags			Profile
//	@Produce		json
//	@Success		200	{object}	map[string]string
//	@Failure		401	{object}	error
//	@Failure		429	{object}	error	"A code was sent in the last minute"
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/me/delete-account [post]
func (app *application) requestAccountDeletionHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := getUserFromContext(r)

	code, err := newSixDigitCode()
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	err = app.store.Profiles.SaveDeletionCode(ctx, user.ID, code, deletionCodeExp)
	if errors.Is(err, store.ErrTooSoon) {
		writeJSONError(w, http.StatusTooManyRequests, "we already sent you a code, please wait a minute before asking again")
		return
	}
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	vars := struct {
		Username string
		Code     string
	}{
		Username: user.Username,
		Code:     code,
	}

	isSandbox := app.config.env != "production"
	if _, err := app.mailer.Send(mailer.DeleteAccountTemplate, user.Username, user.Email, vars, isSandbox); err != nil {
		if err := app.store.Profiles.CancelDeletionCode(ctx, user.ID); err != nil {
			app.logger.Errorw("error removing deletion code", "error", err)
		}
		app.internalServerError(w, r, err)
		return
	}

	app.sendMessage(w, r, "You are about to delete your account. This can't be undone. We've emailed you a code: enter it within 10 minutes to confirm.")
}

// confirmAccountDeletionHandler godoc
//
//	@Summary		Delete my account
//	@Description	Step 2 of 2. Deletes the account and everything in it. This can't be undone.
//	@Tags			Profile
//	@Accept			json
//	@Produce		json
//	@Param			payload	body		DeleteAccountPayload	true	"Code from the email"
//	@Success		200		{object}	map[string]string
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		500		{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/me/delete-account/confirm [post]
func (app *application) confirmAccountDeletionHandler(w http.ResponseWriter, r *http.Request) {
	var payload DeleteAccountPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	ctx := r.Context()
	user := getUserFromContext(r)

	imageKey, err := app.store.Profiles.DeleteAccount(ctx, user.ID, payload.Code)
	if errors.Is(err, store.ErrInvalidCode) {
		app.badRequestResponse(w, r, err)
		return
	}
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	app.deleteImage(ctx, imageKey)
	app.clearUserCache(ctx, user.ID)
	app.chatHub.StopUser(user.ID)
	app.sendMessage(w, r, "your account has been deleted")
}

// sendCurrentProfile reads the profile fresh from the database, so changes show straight away.
func (app *application) sendCurrentProfile(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	p, err := app.store.Profiles.Get(ctx, getUserFromContext(r).ID)
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	res := ProfileResponse{
		ID:               p.ID,
		UUID:             p.UUID,
		Username:         p.Username,
		Email:            p.Email,
		FirstName:        p.FirstName,
		LastName:         p.LastName,
		Bio:              p.Bio,
		DOB:              p.DOB,
		ProfileImageURL:  app.imageURL(ctx, p.ProfileImage),
		TwoFactorEnabled: p.TwoFactorEnabled,
		IsPrivate:        p.IsPrivate,
		CreatedAt:        p.CreatedAt,
		UpdatedAt:        p.UpdatedAt,
	}

	if err := app.jsonResponse(w, http.StatusOK, res); err != nil {
		app.internalServerError(w, r, err)
	}
}

// readImage reads the uploaded file and checks that it really is an image.
func readImage(w http.ResponseWriter, r *http.Request) ([]byte, string, error) {
	// A little extra room for the form around the file
	r.Body = http.MaxBytesReader(w, r.Body, maxImageBytes+64<<10)

	file, _, err := r.FormFile("image")
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return nil, "", errors.New("image must be 5 MB or smaller")
		}
		return nil, "", errors.New("send the picture as a form file called image")
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxImageBytes {
		return nil, "", errors.New("image must be 5 MB or smaller")
	}

	// Look at the contents, because a file name can be changed to anything
	contentType := http.DetectContentType(data)
	if _, ok := imageTypes[contentType]; !ok {
		return nil, "", errors.New("image must be a JPEG, PNG or WebP")
	}

	return data, contentType, nil
}

// imageURL returns a temporary link to the image, or "" if there isn't one.
func (app *application) imageURL(ctx context.Context, key string) string {
	if key == "" || app.images == nil {
		return ""
	}

	url, err := app.images.URL(ctx, key)
	if err != nil {
		app.logger.Errorw("error creating image link", "error", err)
		return ""
	}

	return url
}

// deleteImage only logs a failure, because the user's request has already worked.
func (app *application) deleteImage(ctx context.Context, key string) {
	if key == "" || app.images == nil {
		return
	}

	if err := app.images.Delete(ctx, key); err != nil {
		app.logger.Errorw("error deleting image", "key", key, "error", err)
	}
}

func (app *application) clearUserCache(ctx context.Context, userID int64) {
	if app.config.redisCfg.enabled {
		app.cacheStorage.Users.Delete(ctx, userID)
	}
}

func newSixDigitCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("%06d", n), nil
}
