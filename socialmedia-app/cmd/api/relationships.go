package main

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

type VisibilityPayload struct {
	Visibility string `json:"visibility" validate:"required,oneof=public private" example:"private"`
}

type VisibilityResponse struct {
	Visibility string `json:"visibility"`
}

// blockUserHandler godoc
//
//	@Summary		Block a user
//	@Description	You stop following each other, and neither of you can see the other's profile, posts or comments
//	@Tags			Users
//	@Param			userID	path	int	true	"User ID"
//	@Success		204	"User blocked"
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/{userID}/block [put]
func (app *application) blockUserHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := app.readOtherUserID(w, r, "you can't block yourself")
	if !ok {
		return
	}

	// Check the user exists. This works even if they have already blocked you.
	if _, err := app.getUser(r.Context(), userID); err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	if err := app.store.Relationships.Block(r.Context(), getUserFromContext(r).ID, userID); err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// unblockUserHandler godoc
//
//	@Summary		Unblock a user
//	@Description	Removes your block. It does not bring back the old follows.
//	@Tags			Users
//	@Param			userID	path	int	true	"User ID"
//	@Success		204	"User unblocked"
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/{userID}/unblock [put]
func (app *application) unblockUserHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := app.readOtherUserID(w, r, "you can't unblock yourself")
	if !ok {
		return
	}

	if err := app.store.Relationships.Unblock(r.Context(), getUserFromContext(r).ID, userID); err != nil {
		app.internalServerError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// getBlockedUsersHandler godoc
//
//	@Summary		List the users I have blocked
//	@Description	Newest first
//	@Tags			Profile
//	@Produce		json
//	@Param			limit	query	int	false	"1 to 20 (default 20)"
//	@Param			offset	query	int	false	"Number to skip"
//	@Success		200	{array}	store.Author
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/me/blocked [get]
func (app *application) getBlockedUsersHandler(w http.ResponseWriter, r *http.Request) {
	page, ok := app.readPage(w, r)
	if !ok {
		return
	}

	list, err := app.store.Relationships.GetBlocked(r.Context(), getUserFromContext(r).ID, page)
	app.sendList(w, r, list, err)
}

// updateVisibilityHandler godoc
//
//	@Summary		Make my account private or public
//	@Description	Only your followers can see a private account's posts, and new followers need your permission. Going public accepts everyone who is waiting.
//	@Tags			Profile
//	@Accept			json
//	@Produce		json
//	@Param			payload	body	VisibilityPayload	true	"public or private"
//	@Success		200	{object}	VisibilityResponse
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/me/visibility [patch]
func (app *application) updateVisibilityHandler(w http.ResponseWriter, r *http.Request) {
	var payload VisibilityPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	private := payload.Visibility == "private"
	if err := app.store.Relationships.SetPrivate(r.Context(), getUserFromContext(r).ID, private); err != nil {
		app.internalServerError(w, r, err)
		return
	}

	if err := app.jsonResponse(w, http.StatusOK, VisibilityResponse{Visibility: payload.Visibility}); err != nil {
		app.internalServerError(w, r, err)
	}
}

// getFollowRequestsHandler godoc
//
//	@Summary		List my follow requests
//	@Description	People waiting to follow your private account, oldest first
//	@Tags			Profile
//	@Produce		json
//	@Param			limit	query	int	false	"1 to 20 (default 20)"
//	@Param			offset	query	int	false	"Number to skip"
//	@Success		200	{array}	store.Author
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/me/follow-requests [get]
func (app *application) getFollowRequestsHandler(w http.ResponseWriter, r *http.Request) {
	page, ok := app.readPage(w, r)
	if !ok {
		return
	}

	list, err := app.store.Relationships.GetFollowRequests(r.Context(), getUserFromContext(r).ID, page)
	app.sendList(w, r, list, err)
}

// acceptFollowRequestHandler godoc
//
//	@Summary		Accept a follow request
//	@Description	Lets this person follow you
//	@Tags			Profile
//	@Param			userID	path	int	true	"ID of the person who asked"
//	@Success		204	"Done"
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/me/follow-requests/{userID}/accept [put]
func (app *application) acceptFollowRequestHandler(w http.ResponseWriter, r *http.Request) {
	requesterID, ok := app.readOtherUserID(w, r, "you can't follow yourself")
	if !ok {
		return
	}

	user := getUserFromContext(r)
	if err := app.store.Relationships.AcceptFollowRequest(r.Context(), user.ID, requesterID); err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	app.notify(r.Context(), store.NewNotification{UserID: requesterID, ActorID: user.ID, Type: store.NotificationFollowAccepted})

	w.WriteHeader(http.StatusNoContent)
}

// declineFollowRequestHandler godoc
//
//	@Summary		Decline a follow request
//	@Description	Removes the request. The person is not told.
//	@Tags			Profile
//	@Param			userID	path	int	true	"ID of the person who asked"
//	@Success		204	"Done"
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/me/follow-requests/{userID}/decline [put]
func (app *application) declineFollowRequestHandler(w http.ResponseWriter, r *http.Request) {
	requesterID, ok := app.readOtherUserID(w, r, "you can't follow yourself")
	if !ok {
		return
	}

	if err := app.store.Relationships.DeleteFollowRequest(r.Context(), requesterID, getUserFromContext(r).ID); err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// readOtherUserID reads the user ID from the URL. It must not be the logged-in user.
func (app *application) readOtherUserID(w http.ResponseWriter, r *http.Request, selfMessage string) (int64, bool) {
	userID, err := strconv.ParseInt(chi.URLParam(r, "userID"), 10, 64)
	if err != nil {
		app.badRequestResponse(w, r, errors.New("user ID must be a number"))
		return 0, false
	}

	if userID == getUserFromContext(r).ID {
		app.badRequestResponse(w, r, errors.New(selfMessage))
		return 0, false
	}

	return userID, true
}

// checkCanSeePosts sends a 404 if either user has blocked the other, so nobody can
// tell they were blocked, and a 403 if the account is private and they don't follow it.
func (app *application) checkCanSeePosts(w http.ResponseWriter, r *http.Request, userID int64) bool {
	rel, err := app.store.Relationships.Get(r.Context(), getUserFromContext(r).ID, userID)
	if err != nil {
		app.notFoundOr500(w, r, err)
		return false
	}

	if rel.Blocked {
		app.notFoundResponse(w, r, store.ErrNotFound)
		return false
	}

	if !rel.CanSeePosts {
		writeJSONError(w, http.StatusForbidden, "this account is private")
		return false
	}

	return true
}

func (app *application) notFoundOr500(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, store.ErrNotFound) {
		app.notFoundResponse(w, r, err)
		return
	}

	app.internalServerError(w, r, err)
}
