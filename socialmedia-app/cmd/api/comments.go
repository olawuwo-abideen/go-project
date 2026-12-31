package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

type commentKey string

const commentCtx commentKey = "comment"

type CommentPayload struct {
	Content string `json:"content" validate:"required,max=1000" example:"Great post!"`
}

type ReportCommentPayload struct {
	Reason  string `json:"reason" validate:"required,oneof=spam harassment hate violence nudity misinformation other" example:"spam"`
	Details string `json:"details" validate:"max=500" example:"Posting the same link everywhere"`
}

// createCommentHandler godoc
//
//	@Summary		Comment on a post
//	@Description	Adds a comment under a post
//	@Tags			Comments
//	@Accept			json
//	@Produce		json
//	@Param			id	path	int	true	"Post ID"
//	@Param			payload	body	CommentPayload	true	"Comment"
//	@Success		201	{object}	store.Comment
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/posts/{id}/comments [post]
func (app *application) createCommentHandler(w http.ResponseWriter, r *http.Request) {
	app.createComment(w, r, nil)
}

// getCommentsHandler godoc
//
//	@Summary		List the comments on a post
//	@Description	Newest first. Replies are not included: use replies_count, then the replies endpoint.
//	@Tags			Comments
//	@Produce		json
//	@Param			id	path	int	true	"Post ID"
//	@Param			limit	query	int	false	"1 to 20 (default 20)"
//	@Param			offset	query	int	false	"Number to skip"
//	@Success		200	{array}	store.Comment
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/posts/{id}/comments [get]
func (app *application) getCommentsHandler(w http.ResponseWriter, r *http.Request) {
	page, ok := app.readPage(w, r)
	if !ok {
		return
	}

	comments, err := app.store.Comments.GetByPostID(r.Context(), getPostFromCtx(r).ID, getUserFromContext(r).ID, page)
	app.sendList(w, r, comments, err)
}

// getCommentHandler godoc
//
//	@Summary		Get one comment
//	@Description	Returns one comment under a post
//	@Tags			Comments
//	@Produce		json
//	@Param			id	path	int	true	"Post ID"
//	@Param			commentID	path	int	true	"Comment ID"
//	@Success		200	{object}	store.Comment
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/posts/{id}/comments/{commentID} [get]
func (app *application) getCommentHandler(w http.ResponseWriter, r *http.Request) {
	if err := app.jsonResponse(w, http.StatusOK, getCommentFromCtx(r)); err != nil {
		app.internalServerError(w, r, err)
	}
}

// deleteCommentHandler godoc
//
//	@Summary		Delete my comment
//	@Description	Only the person who wrote the comment can delete it. Its replies are deleted too.
//	@Tags			Comments
//	@Param			id	path	int	true	"Post ID"
//	@Param			commentID	path	int	true	"Comment ID"
//	@Success		204	"Comment deleted"
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		403	{object}	error	"Not your comment"
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/posts/{id}/comments/{commentID} [delete]
func (app *application) deleteCommentHandler(w http.ResponseWriter, r *http.Request) {
	comment := getCommentFromCtx(r)

	if comment.UserID != getUserFromContext(r).ID {
		app.forbiddenResponse(w, r)
		return
	}

	if err := app.store.Comments.Delete(r.Context(), comment.ID); err != nil {
		app.internalServerError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// likeCommentHandler godoc
//
//	@Summary		Like a comment
//	@Description	Likes a comment. Liking it again changes nothing.
//	@Tags			Comments
//	@Produce		json
//	@Param			id	path	int	true	"Post ID"
//	@Param			commentID	path	int	true	"Comment ID"
//	@Success		200	{object}	LikeResponse
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/posts/{id}/comments/{commentID}/like [put]
func (app *application) likeCommentHandler(w http.ResponseWriter, r *http.Request) {
	comment := getCommentFromCtx(r)
	user := getUserFromContext(r)

	err := app.store.Comments.Like(r.Context(), comment.ID, user.ID)
	if err == nil {
		app.notify(r.Context(), store.NewNotification{
			UserID:    comment.UserID,
			ActorID:   user.ID,
			Type:      store.NotificationCommentLike,
			PostID:    &comment.PostID,
			CommentID: &comment.ID,
		})
	}

	app.sendCommentLikes(w, r, err)
}

// unlikeCommentHandler godoc
//
//	@Summary		Unlike a comment
//	@Description	Removes your like from a comment
//	@Tags			Comments
//	@Produce		json
//	@Param			id	path	int	true	"Post ID"
//	@Param			commentID	path	int	true	"Comment ID"
//	@Success		200	{object}	LikeResponse
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/posts/{id}/comments/{commentID}/unlike [put]
func (app *application) unlikeCommentHandler(w http.ResponseWriter, r *http.Request) {
	err := app.store.Comments.Unlike(r.Context(), getCommentFromCtx(r).ID, getUserFromContext(r).ID)
	app.sendCommentLikes(w, r, err)
}

// replyToCommentHandler godoc
//
//	@Summary		Reply to a comment
//	@Description	Adds a reply. You can reply to a reply too.
//	@Tags			Comments
//	@Accept			json
//	@Produce		json
//	@Param			id	path	int	true	"Post ID"
//	@Param			commentID	path	int	true	"Comment ID"
//	@Param			payload	body	CommentPayload	true	"Comment"
//	@Success		201	{object}	store.Comment
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/posts/{id}/comments/{commentID}/replies [post]
func (app *application) replyToCommentHandler(w http.ResponseWriter, r *http.Request) {
	app.createComment(w, r, getCommentFromCtx(r))
}

// getRepliesHandler godoc
//
//	@Summary		List the replies to a comment
//	@Description	Oldest first, so they read like a conversation
//	@Tags			Comments
//	@Produce		json
//	@Param			id	path	int	true	"Post ID"
//	@Param			commentID	path	int	true	"Comment ID"
//	@Param			limit	query	int	false	"1 to 20 (default 20)"
//	@Param			offset	query	int	false	"Number to skip"
//	@Success		200	{array}	store.Comment
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/posts/{id}/comments/{commentID}/replies [get]
func (app *application) getRepliesHandler(w http.ResponseWriter, r *http.Request) {
	page, ok := app.readPage(w, r)
	if !ok {
		return
	}

	replies, err := app.store.Comments.GetReplies(r.Context(), getCommentFromCtx(r).ID, getUserFromContext(r).ID, page)
	app.sendList(w, r, replies, err)
}

// reportCommentHandler godoc
//
//	@Summary		Report a comment
//	@Description	You can report a comment once. Reasons: spam, harassment, hate, violence, nudity, misinformation, other.
//	@Tags			Comments
//	@Accept			json
//	@Produce		json
//	@Param			id	path	int	true	"Post ID"
//	@Param			commentID	path	int	true	"Comment ID"
//	@Param			payload	body	ReportCommentPayload	true	"Why you are reporting it"
//	@Success		200	{object}	map[string]string
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		409	{object}	error	"Already reported"
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/posts/{id}/comments/{commentID}/report [post]
func (app *application) reportCommentHandler(w http.ResponseWriter, r *http.Request) {
	var payload ReportCommentPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	comment := getCommentFromCtx(r)
	user := getUserFromContext(r)

	if comment.UserID == user.ID {
		app.badRequestResponse(w, r, errors.New("you can't report your own comment"))
		return
	}

	err := app.store.Comments.Report(r.Context(), comment.ID, user.ID, payload.Reason, payload.Details)
	switch {
	case err == nil:
		app.sendMessage(w, r, "thank you, your report has been received")
	case errors.Is(err, store.ErrConflict):
		app.conflictResponse(w, r, errors.New("you have already reported this comment"))
	case errors.Is(err, store.ErrNotFound):
		app.notFoundResponse(w, r, err)
	default:
		app.internalServerError(w, r, err)
	}
}

// createComment saves a comment, or a reply when parentID is set.
func (app *application) createComment(w http.ResponseWriter, r *http.Request, parent *store.Comment) {
	var payload CommentPayload
	if err := readJSON(w, r, &payload); err != nil {
		app.badRequestResponse(w, r, err)
		return
	}

	// Trim first, so a comment made only of spaces counts as empty
	payload.Content = strings.TrimSpace(payload.Content)
	if err := Validate.Struct(payload); err != nil {
		app.badRequestResponse(w, r, err)
		return
	}

	// The author always comes from the login token
	user := getUserFromContext(r)

	comment := &store.Comment{
		PostID:  getPostFromCtx(r).ID,
		UserID:  user.ID,
		Content: payload.Content,
		User: store.Author{
			ID:           user.ID,
			Username:     user.Username,
			FirstName:    user.FirstName,
			LastName:     user.LastName,
			ProfileImage: store.FileKey(user.ProfileImage),
		},
	}

	if parent != nil {
		comment.ParentID = &parent.ID
	}

	err := app.store.Comments.Create(r.Context(), comment)
	if errors.Is(err, store.ErrNotFound) {
		app.notFoundResponse(w, r, err)
		return
	}
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	app.notifyAboutComment(r, comment, parent)

	if err := app.jsonResponse(w, http.StatusCreated, comment); err != nil {
		app.internalServerError(w, r, err)
	}
}

// notifyAboutComment tells the person being replied to, and the author of the post.
// Someone who is both only hears once.
func (app *application) notifyAboutComment(r *http.Request, comment, parent *store.Comment) {
	n := store.NewNotification{ActorID: comment.UserID, PostID: &comment.PostID, CommentID: &comment.ID}

	if parent != nil {
		n.UserID, n.Type = parent.UserID, store.NotificationReply
		app.notify(r.Context(), n)
	}

	if post := getPostFromCtx(r); parent == nil || parent.UserID != post.UserID {
		n.UserID, n.Type = post.UserID, store.NotificationComment
		app.notify(r.Context(), n)
	}
}

// sendCommentLikes sends the new count after a like or unlike.
func (app *application) sendCommentLikes(w http.ResponseWriter, r *http.Request, err error) {
	var comment *store.Comment
	if err == nil {
		old := getCommentFromCtx(r)
		comment, err = app.store.Comments.GetByID(r.Context(), old.PostID, old.ID, getUserFromContext(r).ID)
	}
	if errors.Is(err, store.ErrNotFound) {
		app.notFoundResponse(w, r, err)
		return
	}
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	res := LikeResponse{LikesCount: comment.LikesCount, LikedByMe: comment.LikedByMe}
	if err := app.jsonResponse(w, http.StatusOK, res); err != nil {
		app.internalServerError(w, r, err)
	}
}

// commentsContextMiddleware loads the comment in the URL. It runs after postsContextMiddleware.
func (app *application) commentsContextMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(chi.URLParam(r, "commentID"), 10, 64)
		if err != nil {
			app.badRequestResponse(w, r, errors.New("comment ID must be a number"))
			return
		}

		ctx := r.Context()

		comment, err := app.store.Comments.GetByID(ctx, getPostFromCtx(r).ID, id, getUserFromContext(r).ID)
		if errors.Is(err, store.ErrNotFound) {
			app.notFoundResponse(w, r, err)
			return
		}
		if err != nil {
			app.internalServerError(w, r, err)
			return
		}

		ctx = context.WithValue(ctx, commentCtx, comment)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func getCommentFromCtx(r *http.Request) *store.Comment {
	comment, _ := r.Context().Value(commentCtx).(*store.Comment)
	return comment
}
