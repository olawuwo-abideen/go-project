package main

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

// getCurrentUserPostsHandler godoc
//
//	@Summary		Get all my posts
//	@Description	Returns the posts written by the logged-in user, newest first
//	@Tags			Posts
//	@Produce		json
//	@Param			limit	query		int		false	"Posts per page, 1 to 20 (default 20)"
//	@Param			offset	query		int		false	"Number of posts to skip"
//	@Param			sort	query		string	false	"asc or desc"
//	@Param			tags	query		string	false	"Tags, separated by commas"
//	@Param			search	query		string	false	"Search titles and content"
//	@Success		200		{object}	[]store.PostWithMetadata
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		500		{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/me/posts [get]
func (app *application) getCurrentUserPostsHandler(w http.ResponseWriter, r *http.Request) {
	app.sendPostsByUser(w, r, getUserFromContext(r).ID)
}

// getCurrentUserPostByIDHandler godoc
//
//	@Summary		Get one of my posts
//	@Description	Returns one post with its comments, only if the logged-in user wrote it
//	@Tags			Posts
//	@Produce		json
//	@Param			postID	path		int	true	"Post ID"
//	@Success		200		{object}	store.PostWithMetadata
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		404		{object}	error	"No such post, or it isn't yours"
//	@Failure		500		{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/me/posts/{postID} [get]
func (app *application) getCurrentUserPostByIDHandler(w http.ResponseWriter, r *http.Request) {
	post := getPostFromCtx(r)

	if post.UserID != getUserFromContext(r).ID {
		app.notFoundResponse(w, r, errors.New("post belongs to another user"))
		return
	}

	app.sendPost(w, r, post)
}

// getUserPostsHandler godoc
//
//	@Summary		Get all posts by a user
//	@Description	Returns the posts written by any user, newest first
//	@Tags			Posts
//	@Produce		json
//	@Param			userID	path		int		true	"User ID"
//	@Param			limit	query		int		false	"Posts per page, 1 to 20 (default 20)"
//	@Param			offset	query		int		false	"Number of posts to skip"
//	@Param			sort	query		string	false	"asc or desc"
//	@Param			tags	query		string	false	"Tags, separated by commas"
//	@Param			search	query		string	false	"Search titles and content"
//	@Success		200		{object}	[]store.PostWithMetadata
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		404		{object}	error	"User not found"
//	@Failure		500		{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/{userID}/posts [get]
func (app *application) getUserPostsHandler(w http.ResponseWriter, r *http.Request) {
	userID, err := strconv.ParseInt(chi.URLParam(r, "userID"), 10, 64)
	if err != nil {
		app.badRequestResponse(w, r, errors.New("user ID must be a number"))
		return
	}

	// An unknown user should be a 404, not an empty list
	if _, err := app.getUser(r.Context(), userID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			app.notFoundResponse(w, r, err)
			return
		}
		app.internalServerError(w, r, err)
		return
	}

	app.sendPostsByUser(w, r, userID)
}

// sendPostsByUser reads the paging options and sends that page of the user's posts.
func (app *application) sendPostsByUser(w http.ResponseWriter, r *http.Request, userID int64) {
	fq := store.PaginatedFeedQuery{
		Limit: 20,
		Sort:  "desc",
		Tags:  []string{},
	}

	fq, err := fq.Parse(r)
	if err != nil {
		app.badRequestResponse(w, r, err)
		return
	}

	if err := Validate.Struct(fq); err != nil {
		app.badRequestResponse(w, r, err)
		return
	}

	posts, err := app.store.Posts.GetByUserID(r.Context(), userID, getUserFromContext(r).ID, fq)
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	if err := app.jsonResponse(w, http.StatusOK, posts); err != nil {
		app.internalServerError(w, r, err)
	}
}
