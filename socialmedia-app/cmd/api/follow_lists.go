package main

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

// getFollowersHandler godoc
//
//	@Summary		List a user's followers
//	@Description	Returns the people who follow this user, newest first
//	@Tags			Users
//	@Produce		json
//	@Param			userID	path		int	true	"User ID"
//	@Param			limit	query		int	false	"1 to 20 (default 20)"
//	@Param			offset	query		int	false	"Number to skip"
//	@Success		200		{array}		store.Author
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		404		{object}	error
//	@Failure		500		{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/{userID}/followers [get]
func (app *application) getFollowersHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := app.readUserID(w, r)
	if !ok {
		return
	}
	page, ok := app.readPage(w, r)
	if !ok {
		return
	}

	users, err := app.store.Followers.GetFollowers(r.Context(), userID, page)
	app.sendList(w, r, users, err)
}

// getFollowingHandler godoc
//
//	@Summary		List who a user follows
//	@Description	Returns the people this user follows, newest first
//	@Tags			Users
//	@Produce		json
//	@Param			userID	path		int	true	"User ID"
//	@Param			limit	query		int	false	"1 to 20 (default 20)"
//	@Param			offset	query		int	false	"Number to skip"
//	@Success		200		{array}		store.Author
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		404		{object}	error
//	@Failure		500		{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/{userID}/following [get]
func (app *application) getFollowingHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := app.readUserID(w, r)
	if !ok {
		return
	}
	page, ok := app.readPage(w, r)
	if !ok {
		return
	}

	users, err := app.store.Followers.GetFollowing(r.Context(), userID, page)
	app.sendList(w, r, users, err)
}

// readUserID reads the user ID from the URL and checks that the user exists.
func (app *application) readUserID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	userID, err := strconv.ParseInt(chi.URLParam(r, "userID"), 10, 64)
	if err != nil {
		app.badRequestResponse(w, r, errors.New("user ID must be a number"))
		return 0, false
	}

	if _, err := app.getUser(r.Context(), userID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			app.notFoundResponse(w, r, err)
		} else {
			app.internalServerError(w, r, err)
		}
		return 0, false
	}

	return userID, true
}
