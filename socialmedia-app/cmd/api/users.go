package main

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

type userKey string

const userCtx userKey = "user"

// GetUser godoc
//
//	@Summary		Fetches a user profile
//	@Description	Fetches another user's public profile by ID
//	@Tags			Users
//	@Accept			json
//	@Produce		json
//	@Param			id	path		int	true	"User ID"
//	@Success		200	{object}	PublicProfileResponse
//	@Failure		400	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/{id} [get]
func (app *application) getUserHandler(w http.ResponseWriter, r *http.Request) {
	userID, err := strconv.ParseInt(chi.URLParam(r, "userID"), 10, 64)
	if err != nil {
		app.badRequestResponse(w, r, err)
		return
	}

	user, err := app.getUser(r.Context(), userID)
	if err != nil {
		switch err {
		case store.ErrNotFound:
			app.notFoundResponse(w, r, err)
			return
		default:
			app.internalServerError(w, r, err)
			return
		}
	}

	rel, err := app.store.Relationships.Get(r.Context(), getUserFromContext(r).ID, userID)
	if err != nil {
		app.notFoundOr500(w, r, err)
		return
	}
	if rel.Blocked {
		app.notFoundResponse(w, r, store.ErrNotFound)
		return
	}

	// Only send what other people are allowed to see
	res := PublicProfileResponse{
		ID:              user.ID,
		UUID:            user.UUID,
		Username:        user.Username,
		FirstName:       user.FirstName,
		LastName:        user.LastName,
		Bio:             user.Bio,
		ProfileImageURL: app.imageURL(r.Context(), user.ProfileImage),
		IsPrivate:       rel.IsPrivate,
		FollowStatus:    rel.FollowStatus,
		CreatedAt:       user.CreatedAt,
	}

	if err := app.jsonResponse(w, http.StatusOK, res); err != nil {
		app.internalServerError(w, r, err)
	}
}

// FollowUser godoc
//
//	@Summary		Follows a user
//	@Description	Follows a user by ID. For a private account, this sends a follow request instead.
//	@Tags			Users
//	@Accept			json
//	@Produce		json
//	@Param			userID	path		int		true	"User ID"
//	@Success		202		{object}	map[string]string	"Follow request sent"
//	@Success		204		{string}	string	"User followed"
//	@Failure		400		{object}	error	"User payload missing"
//	@Failure		404		{object}	error	"User not found"
//	@Security		ApiKeyAuth
//	@Router			/users/{userID}/follow [put]
func (app *application) followUserHandler(w http.ResponseWriter, r *http.Request) {
	followerUser := getUserFromContext(r)

	followedID, err := strconv.ParseInt(chi.URLParam(r, "userID"), 10, 64)
	if err != nil {
		app.badRequestResponse(w, r, err)
		return
	}

	if followedID == followerUser.ID {
		app.badRequestResponse(w, r, errors.New("you can't follow yourself"))
		return
	}

	ctx := r.Context()

	rel, err := app.store.Relationships.Get(ctx, followerUser.ID, followedID)
	if err != nil {
		app.notFoundOr500(w, r, err)
		return
	}
	if rel.Blocked {
		app.notFoundResponse(w, r, store.ErrNotFound)
		return
	}

	// A private account has to say yes first
	if rel.IsPrivate && rel.FollowStatus != store.FollowStatusFollowing {
		if err := app.store.Relationships.RequestFollow(ctx, followerUser.ID, followedID); err != nil {
			app.notFoundOr500(w, r, err)
			return
		}
		app.notify(ctx, store.NewNotification{UserID: followedID, ActorID: followerUser.ID, Type: store.NotificationFollowRequest})

		if err := app.jsonResponse(w, http.StatusAccepted, map[string]string{"message": "follow request sent"}); err != nil {
			app.internalServerError(w, r, err)
		}
		return
	}

	if err := app.store.Followers.Follow(ctx, followedID, followerUser.ID); err != nil {
		switch err {
		case store.ErrConflict:
			app.conflictResponse(w, r, err)
			return
		case store.ErrNotFound:
			app.notFoundResponse(w, r, err)
			return
		default:
			app.internalServerError(w, r, err)
			return
		}
	}

	app.notify(ctx, store.NewNotification{UserID: followedID, ActorID: followerUser.ID, Type: store.NotificationFollow})

	w.WriteHeader(http.StatusNoContent)
}

// UnfollowUser godoc
//
//	@Summary		Unfollow a user
//	@Description	Unfollow a user by ID, or cancel your follow request
//	@Tags			Users
//	@Accept			json
//	@Produce		json
//	@Param			userID	path		int		true	"User ID"
//	@Success		204		{string}	string	"User unfollowed"
//	@Failure		400		{object}	error	"User payload missing"
//	@Failure		404		{object}	error	"User not found"
//	@Security		ApiKeyAuth
//	@Router			/users/{userID}/unfollow [put]
func (app *application) unfollowUserHandler(w http.ResponseWriter, r *http.Request) {
	followerUser := getUserFromContext(r)

	unfollowedID, err := strconv.ParseInt(chi.URLParam(r, "userID"), 10, 64)
	if err != nil {
		app.badRequestResponse(w, r, err)
		return
	}
	ctx := r.Context()

	// Cancel the request, if there is one
	err = app.store.Relationships.DeleteFollowRequest(ctx, followerUser.ID, unfollowedID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		app.internalServerError(w, r, err)
		return
	}

	if err := app.store.Followers.Unfollow(ctx, unfollowedID, followerUser.ID); err != nil {
		app.internalServerError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// ActivateUser godoc
//
//	@Summary		Activates/Register a user
//	@Description	Activates/Register a user by invitation token
//	@Tags			Users
//	@Produce		json
//	@Param			token	path		string	true	"Invitation token"
//	@Success		204		{string}	string	"User activated"
//	@Failure		404		{object}	error
//	@Failure		500		{object}	error
//	@Router			/users/activate/{token} [put]
func (app *application) activateUserHandler(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")

	err := app.store.Users.Activate(r.Context(), token)
	if err != nil {
		switch err {
		case store.ErrNotFound:
			app.notFoundResponse(w, r, err)
		default:
			app.internalServerError(w, r, err)
		}
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func getUserFromContext(r *http.Request) *store.User {
	user, _ := r.Context().Value(userCtx).(*store.User)
	return user
}
