package main

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

type SuspendUserPayload struct {
	Days   int    `json:"days" validate:"required,min=1,max=365" example:"7"`
	Reason string `json:"reason" validate:"required,max=500" example:"Repeated spam"`
}

type ReasonPayload struct {
	Reason string `json:"reason" validate:"required,max=500" example:"Breaks the community rules"`
}

type AdminUpdateUserPayload struct {
	Username  *string `json:"username,omitempty" validate:"omitempty,min=1,max=100" example:"johndoe"`
	FirstName *string `json:"firstname,omitempty" validate:"omitempty,min=1,max=100" example:"John"`
	LastName  *string `json:"lastname,omitempty" validate:"omitempty,min=1,max=100" example:"Doe"`
	Bio       *string `json:"bio,omitempty" validate:"omitempty,max=500" example:""`
	Role      *string `json:"role,omitempty" validate:"omitempty,oneof=user moderator admin" example:"user"`
	Status    *string `json:"status,omitempty" validate:"omitempty,oneof=active" example:"active"` // active lifts a suspension or ban
}

// adminGetUsersHandler godoc
//
//	@Summary		List users
//	@Description	Newest first
//	@Tags			Admin
//	@Produce		json
//	@Param			search	query	string	false	"Username, email or name"
//	@Param			status	query	string	false	"active, unverified, suspended or banned"
//	@Param			limit	query	int	false	"1 to 20 (default 20)"
//	@Param			offset	query	int	false	"Number to skip"
//	@Success		200	{array}	store.AdminUser
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		AdminAuth
//	@Router			/admin/users [get]
func (app *application) adminGetUsersHandler(w http.ResponseWriter, r *http.Request) {
	status, ok := app.readChoice(w, r, "status", "active", "unverified", "suspended", "banned")
	if !ok {
		return
	}
	page, ok := app.readPage(w, r)
	if !ok {
		return
	}

	filter := store.UserFilter{Search: r.URL.Query().Get("search"), Status: status}
	users, err := app.store.Admin.GetUsers(r.Context(), filter, page)
	app.sendList(w, r, users, err)
}

// adminGetUserHandler godoc
//
//	@Summary		Get user details
//	@Description	Includes how many posts, followers and reports they have
//	@Tags			Admin
//	@Produce		json
//	@Param			userID	path	int	true	"User ID"
//	@Success		200	{object}	store.AdminUserDetails
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		AdminAuth
//	@Router			/admin/users/{userID} [get]
func (app *application) adminGetUserHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := app.readID(w, r, "userID", "user")
	if !ok {
		return
	}

	app.sendAdminUser(w, r, userID)
}

// adminUpdateUserHandler godoc
//
//	@Summary		Update a user
//	@Description	Changes only the fields you send. Send status active to lift a suspension or a ban.
//	@Tags			Admin
//	@Accept			json
//	@Produce		json
//	@Param			userID	path	int	true	"User ID"
//	@Param			payload	body	AdminUpdateUserPayload	true	"Fields to change"
//	@Success		200	{object}	store.AdminUserDetails
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		409	{object}	error	"Username already taken"
//	@Failure		500	{object}	error
//	@Security		AdminAuth
//	@Router			/admin/users/{userID} [patch]
func (app *application) adminUpdateUserHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := app.readID(w, r, "userID", "user")
	if !ok {
		return
	}

	var payload AdminUpdateUserPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	if payload == (AdminUpdateUserPayload{}) {
		app.badRequestResponse(w, r, errors.New("send at least one field to change"))
		return
	}

	ctx := r.Context()
	entry := app.audit(r, "user.update", "user", strconv.FormatInt(userID, 10), map[string]any{"changes": payload})

	err := app.store.Admin.UpdateUser(ctx, userID, store.AdminUserUpdate{
		Username:  payload.Username,
		FirstName: payload.FirstName,
		LastName:  payload.LastName,
		Bio:       payload.Bio,
		Role:      payload.Role,
		Activate:  payload.Status != nil,
	}, entry)
	if errors.Is(err, store.ErrDuplicateUsername) {
		app.conflictResponse(w, r, err)
		return
	}
	if err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	app.clearUserCache(ctx, userID)
	app.sendAdminUser(w, r, userID)
}

// adminSuspendUserHandler godoc
//
//	@Summary		Suspend a user
//	@Description	Logs them out everywhere, and stops them logging in for a number of days
//	@Tags			Admin
//	@Accept			json
//	@Produce		json
//	@Param			userID	path	int	true	"User ID"
//	@Param			payload	body	SuspendUserPayload	true	"How long, and why"
//	@Success		200	{object}	store.AdminUserDetails
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		409	{object}	error	"Already banned"
//	@Failure		500	{object}	error
//	@Security		AdminAuth
//	@Router			/admin/users/{userID}/suspend [post]
func (app *application) adminSuspendUserHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := app.readID(w, r, "userID", "user")
	if !ok {
		return
	}

	var payload SuspendUserPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	until := time.Now().AddDate(0, 0, payload.Days)
	entry := app.audit(r, "user.suspend", "user", strconv.FormatInt(userID, 10), map[string]any{"days": payload.Days, "reason": payload.Reason})

	err := app.store.Admin.SuspendUser(r.Context(), userID, until, payload.Reason, entry)
	app.sendStoppedUser(w, r, userID, err)
}

// adminBanUserHandler godoc
//
//	@Summary		Ban a user
//	@Description	Logs them out everywhere, stops them logging in, and hides their profile, posts and comments
//	@Tags			Admin
//	@Accept			json
//	@Produce		json
//	@Param			userID	path	int	true	"User ID"
//	@Param			payload	body	ReasonPayload	true	"Why"
//	@Success		200	{object}	store.AdminUserDetails
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		409	{object}	error	"Already banned"
//	@Failure		500	{object}	error
//	@Security		AdminAuth
//	@Router			/admin/users/{userID}/ban [post]
func (app *application) adminBanUserHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := app.readID(w, r, "userID", "user")
	if !ok {
		return
	}

	var payload ReasonPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	entry := app.audit(r, "user.ban", "user", strconv.FormatInt(userID, 10), map[string]any{"reason": payload.Reason})

	err := app.store.Admin.BanUser(r.Context(), userID, payload.Reason, entry)
	app.sendStoppedUser(w, r, userID, err)
}

// sendStoppedUser finishes a suspend or ban.
func (app *application) sendStoppedUser(w http.ResponseWriter, r *http.Request, userID int64, err error) {
	if errors.Is(err, store.ErrConflict) {
		app.conflictResponse(w, r, errors.New("this user is already banned"))
		return
	}
	if err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	app.clearUserCache(r.Context(), userID)
	app.chatHub.StopUser(userID)
	app.sendAdminUser(w, r, userID)
}

func (app *application) sendAdminUser(w http.ResponseWriter, r *http.Request, userID int64) {
	user, err := app.store.Admin.GetUser(r.Context(), userID)
	if err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	if err := app.jsonResponse(w, http.StatusOK, user); err != nil {
		app.internalServerError(w, r, err)
	}
}

// checkAccountStatus stops a suspended or banned user from logging in.
func (app *application) checkAccountStatus(w http.ResponseWriter, r *http.Request, userID int64) bool {
	status, err := app.store.Admin.GetAccountStatus(r.Context(), userID)
	if err != nil {
		app.internalServerError(w, r, err)
		return false
	}

	if status.Banned {
		writeJSONError(w, http.StatusForbidden, "your account has been banned")
		return false
	}
	if status.SuspendedUntil != nil {
		until := status.SuspendedUntil.UTC().Format("2 January 2006 at 15:04 UTC")
		writeJSONError(w, http.StatusForbidden, fmt.Sprintf("your account is suspended until %s", until))
		return false
	}

	return true
}
