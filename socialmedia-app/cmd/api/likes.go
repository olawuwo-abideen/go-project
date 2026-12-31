package main

import (
	"errors"
	"net/http"

	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

type LikeResponse struct {
	LikesCount int  `json:"likes_count"`
	LikedByMe  bool `json:"liked_by_me"`
}

// likePostHandler godoc
//
//	@Summary		Like a post
//	@Description	Likes a post by ID. Liking it again changes nothing.
//	@Tags			Posts
//	@Produce		json
//	@Param			id	path		int	true	"Post ID"
//	@Success		200	{object}	LikeResponse
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/posts/{id}/like [put]
func (app *application) likePostHandler(w http.ResponseWriter, r *http.Request) {
	post := getPostFromCtx(r)
	user := getUserFromContext(r)

	err := app.store.Likes.Like(r.Context(), post.ID, user.ID)
	if errors.Is(err, store.ErrNotFound) {
		app.notFoundResponse(w, r, err)
		return
	}
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	app.notify(r.Context(), store.NewNotification{
		UserID:  post.UserID,
		ActorID: user.ID,
		Type:    store.NotificationPostLike,
		PostID:  &post.ID,
	})

	app.sendLikes(w, r, post.ID, user.ID)
}

// unlikePostHandler godoc
//
//	@Summary		Unlike a post
//	@Description	Removes your like from a post by ID
//	@Tags			Posts
//	@Produce		json
//	@Param			id	path		int	true	"Post ID"
//	@Success		200	{object}	LikeResponse
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/posts/{id}/unlike [put]
func (app *application) unlikePostHandler(w http.ResponseWriter, r *http.Request) {
	post := getPostFromCtx(r)
	user := getUserFromContext(r)

	if err := app.store.Likes.Unlike(r.Context(), post.ID, user.ID); err != nil {
		app.internalServerError(w, r, err)
		return
	}

	app.sendLikes(w, r, post.ID, user.ID)
}

// getPostLikesHandler godoc
//
//	@Summary		List who liked a post
//	@Description	Returns the users who liked a post, newest like first
//	@Tags			Posts
//	@Produce		json
//	@Param			id		path		int	true	"Post ID"
//	@Param			limit	query		int	false	"1 to 20 (default 20)"
//	@Param			offset	query		int	false	"Number to skip"
//	@Success		200		{array}		store.Author
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		404		{object}	error
//	@Failure		500		{object}	error
//	@Security		ApiKeyAuth
//	@Router			/posts/{id}/likes [get]
func (app *application) getPostLikesHandler(w http.ResponseWriter, r *http.Request) {
	page, ok := app.readPage(w, r)
	if !ok {
		return
	}

	users, err := app.store.Likes.GetUsers(r.Context(), getPostFromCtx(r).ID, getUserFromContext(r).ID, page)
	app.sendList(w, r, users, err)
}

// getPostLikesCountHandler godoc
//
//	@Summary		Get a post's like count
//	@Description	Returns the number of likes, and whether you are one of them
//	@Tags			Posts
//	@Produce		json
//	@Param			id	path		int	true	"Post ID"
//	@Success		200	{object}	LikeResponse
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/posts/{id}/likes/count [get]
func (app *application) getPostLikesCountHandler(w http.ResponseWriter, r *http.Request) {
	app.sendLikes(w, r, getPostFromCtx(r).ID, getUserFromContext(r).ID)
}

// sendLikes sends the new count, so the app can update the heart straight away.
func (app *application) sendLikes(w http.ResponseWriter, r *http.Request, postID, userID int64) {
	count, likedByMe, err := app.store.Likes.Get(r.Context(), postID, userID)
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	if err := app.jsonResponse(w, http.StatusOK, LikeResponse{LikesCount: count, LikedByMe: likedByMe}); err != nil {
		app.internalServerError(w, r, err)
	}
}
