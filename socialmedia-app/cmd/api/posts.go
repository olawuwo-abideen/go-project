package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

type postKey string

const postCtx postKey = "post"

type CreatePostPayload struct {
	Title   string   `json:"title" validate:"required,max=100" example:"My first post"`
	Content string   `json:"content" validate:"required,max=1000" example:"Hello everyone"`
	Tags    []string `json:"tags" validate:"max=5,dive,required,max=100" example:"go,backend"`
}

// CreatePost godoc
//
//	@Summary		Creates a post
//	@Description	Creates a post
//	@Tags			Posts
//	@Accept			json
//	@Produce		json
//	@Param			payload	body		CreatePostPayload	true	"Post payload"
//	@Success		201		{object}	store.Post
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		500		{object}	error
//	@Security		ApiKeyAuth
//	@Router			/posts [post]
func (app *application) createPostHandler(w http.ResponseWriter, r *http.Request) {
	var payload CreatePostPayload
	if err := readJSON(w, r, &payload); err != nil {
		app.badRequestResponse(w, r, err)
		return
	}

	if err := Validate.Struct(payload); err != nil {
		app.badRequestResponse(w, r, err)
		return
	}

	// The owner always comes from the login token, never from the request body
	user := getUserFromContext(r)

	post := &store.Post{
		Title:    payload.Title,
		Content:  payload.Content,
		Tags:     payload.Tags,
		UserID:   user.ID,
		Comments: []store.Comment{},
		Images:   store.PostImages{},
		User: store.Author{
			ID:           user.ID,
			Username:     user.Username,
			FirstName:    user.FirstName,
			LastName:     user.LastName,
			ProfileImage: store.FileKey(user.ProfileImage),
		},
	}
	if post.Tags == nil {
		post.Tags = []string{} // so apps get [] and not null
	}

	ctx := r.Context()

	if err := app.store.Posts.Create(ctx, post); err != nil {
		app.internalServerError(w, r, err)
		return
	}

	if err := app.jsonResponse(w, http.StatusCreated, post); err != nil {
		app.internalServerError(w, r, err)
		return
	}
}

// GetPost godoc
//
//	@Summary		Fetches a post
//	@Description	Fetches a post by ID
//	@Tags			Posts
//	@Accept			json
//	@Produce		json
//	@Param			id	path		int	true	"Post ID"
//	@Success		200	{object}	store.PostWithMetadata
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/posts/{id} [get]
func (app *application) getPostHandler(w http.ResponseWriter, r *http.Request) {
	app.sendPost(w, r, getPostFromCtx(r))
}

// sendPost adds the newest 20 comments and the counts, then sends the post.
// The rest of the comments come from /posts/{id}/comments.
func (app *application) sendPost(w http.ResponseWriter, r *http.Request, post *store.Post) {
	ctx := r.Context()
	viewerID := getUserFromContext(r).ID

	comments, err := app.store.Comments.GetByPostID(ctx, post.ID, viewerID, store.Page{Limit: maxPageSize})
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	post.Comments = comments

	post.LikesCount, post.LikedByMe, err = app.store.Likes.Get(ctx, post.ID, viewerID)
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	commentsCount, err := app.store.Comments.CountByPostID(ctx, post.ID)
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	res := store.PostWithMetadata{Post: *post, CommentsCount: commentsCount}
	if err := app.jsonResponse(w, http.StatusOK, res); err != nil {
		app.internalServerError(w, r, err)
	}
}

// DeletePost godoc
//
//	@Summary		Deletes a post
//	@Description	Deletes one of your own posts
//	@Tags			Posts
//	@Accept			json
//	@Produce		json
//	@Param			id	path		int	true	"Post ID"
//	@Success		204	"Post deleted"
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		403	{object}	error	"Not your post"
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/posts/{id} [delete]
func (app *application) deletePostHandler(w http.ResponseWriter, r *http.Request) {
	post := getPostFromCtx(r)

	imageKeys, err := app.store.Posts.Delete(r.Context(), post.ID)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			app.notFoundResponse(w, r, err)
		default:
			app.internalServerError(w, r, err)
		}
		return
	}

	app.deleteImages(imageKeys)
	w.WriteHeader(http.StatusNoContent)
}

type UpdatePostPayload struct {
	Title   *string   `json:"title" validate:"omitempty,min=1,max=100" example:"New title"`
	Content *string   `json:"content" validate:"omitempty,min=1,max=1000" example:"New content"`
	Tags    *[]string `json:"tags" validate:"omitempty,max=5,dive,required,max=100"`
}

// UpdatePost godoc
//
//	@Summary		Updates a post
//	@Description	Updates one of your own posts. Only the fields you send are changed.
//	@Tags			Posts
//	@Accept			json
//	@Produce		json
//	@Param			id		path		int					true	"Post ID"
//	@Param			payload	body		UpdatePostPayload	true	"Post payload"
//	@Success		200		{object}	store.PostWithMetadata
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		403		{object}	error	"Not your post"
//	@Failure		404		{object}	error
//	@Failure		409		{object}	error	"Changed by another request"
//	@Failure		500		{object}	error
//	@Security		ApiKeyAuth
//	@Router			/posts/{id} [patch]
func (app *application) updatePostHandler(w http.ResponseWriter, r *http.Request) {
	post := getPostFromCtx(r)

	var payload UpdatePostPayload
	if err := readJSON(w, r, &payload); err != nil {
		app.badRequestResponse(w, r, err)
		return
	}

	if err := Validate.Struct(payload); err != nil {
		app.badRequestResponse(w, r, err)
		return
	}

	if payload.Content != nil {
		post.Content = *payload.Content
	}
	if payload.Title != nil {
		post.Title = *payload.Title
	}
	if payload.Tags != nil {
		post.Tags = *payload.Tags
	}

	ctx := r.Context()

	err := app.updatePost(ctx, post)
	if errors.Is(err, store.ErrConflict) {
		app.conflictResponse(w, r, errors.New("this post was changed or deleted, please reload it"))
		return
	}
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	app.sendPost(w, r, post)
}

func (app *application) postsContextMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		idParam := chi.URLParam(r, "postID")
		id, err := strconv.ParseInt(idParam, 10, 64)
		if err != nil {
			app.badRequestResponse(w, r, errors.New("post ID must be a number"))
			return
		}

		ctx := r.Context()

		post, err := app.store.Posts.GetByID(ctx, id)
		if err != nil {
			switch {
			case errors.Is(err, store.ErrNotFound):
				app.notFoundResponse(w, r, err)
			default:
				app.internalServerError(w, r, err)
			}
			return
		}

		// Everything under /posts/{id} runs through here, so this one check also
		// protects the comments and likes
		if !app.checkCanSeePosts(w, r, post.UserID) {
			return
		}

		ctx = context.WithValue(ctx, postCtx, post)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func getPostFromCtx(r *http.Request) *store.Post {
	post, _ := r.Context().Value(postCtx).(*store.Post)
	return post
}

func (app *application) updatePost(ctx context.Context, post *store.Post) error {
	if err := app.store.Posts.Update(ctx, post); err != nil {
		return err
	}

	// Only clear the cache when Redis is on
	if app.config.redisCfg.enabled {
		app.cacheStorage.Users.Delete(ctx, post.UserID)
	}

	return nil
}
