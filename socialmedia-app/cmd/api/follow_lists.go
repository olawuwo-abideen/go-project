package main

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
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
//	@Failure		403		{object}	error	"Private account"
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

	users, err := app.store.Followers.GetFollowers(r.Context(), userID, getUserFromContext(r).ID, page)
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
//	@Failure		403		{object}	error	"Private account"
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

	users, err := app.store.Followers.GetFollowing(r.Context(), userID, getUserFromContext(r).ID, page)
	app.sendList(w, r, users, err)
}

// readUserID reads the user ID from the URL, and checks that the logged-in user
// is allowed to see that account.
func (app *application) readUserID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	userID, err := strconv.ParseInt(chi.URLParam(r, "userID"), 10, 64)
	if err != nil {
		app.badRequestResponse(w, r, errors.New("user ID must be a number"))
		return 0, false
	}

	return userID, app.checkCanSeePosts(w, r, userID)
}
