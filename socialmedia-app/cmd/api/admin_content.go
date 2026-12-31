package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

// adminGetPostsHandler godoc
//
//	@Summary		List posts
//	@Description	Includes private and removed ones, newest first
//	@Tags			Admin
//	@Produce		json
//	@Param			search	query	string	false	"Words to look for"
//	@Param			status	query	string	false	"visible or removed"
//	@Param			user_id	query	int	false	"Only this user"
//	@Param			limit	query	int	false	"1 to 20 (default 20)"
//	@Param			offset	query	int	false	"Number to skip"
//	@Success		200	{array}	store.AdminPost
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		AdminAuth
//	@Router			/admin/posts [get]
func (app *application) adminGetPostsHandler(w http.ResponseWriter, r *http.Request) {
	filter, ok := app.readContentFilter(w, r)
	if !ok {
		return
	}
	page, ok := app.readPage(w, r)
	if !ok {
		return
	}

	posts, err := app.store.Admin.GetPosts(r.Context(), filter, page)
	app.sendList(w, r, posts, err)
}

// adminRemovePostHandler godoc
//
//	@Summary		Remove a post
//	@Description	Hides the post from everyone, including its author. It stays in the database as a record.
//	@Tags			Admin
//	@Accept			json
//	@Produce		json
//	@Param			postID	path	int	true	"Post ID"
//	@Param			payload	body	ReasonPayload	true	"Why"
//	@Success		200	{object}	map[string]string
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		409	{object}	error	"Already removed"
//	@Failure		500	{object}	error
//	@Security		AdminAuth
//	@Router			/admin/posts/{postID}/remove [post]
func (app *application) adminRemovePostHandler(w http.ResponseWriter, r *http.Request) {
	app.removeContent(w, r, "post", app.store.Admin.RemovePost)
}

// adminGetCommentsHandler godoc
//
//	@Summary		List comments
//	@Description	Includes private and removed ones, newest first
//	@Tags			Admin
//	@Produce		json
//	@Param			search	query	string	false	"Words to look for"
//	@Param			status	query	string	false	"visible or removed"
//	@Param			user_id	query	int	false	"Only this user"
//	@Param			limit	query	int	false	"1 to 20 (default 20)"
//	@Param			offset	query	int	false	"Number to skip"
//	@Success		200	{array}	store.AdminComment
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		AdminAuth
//	@Router			/admin/comments [get]
func (app *application) adminGetCommentsHandler(w http.ResponseWriter, r *http.Request) {
	filter, ok := app.readContentFilter(w, r)
	if !ok {
		return
	}
	page, ok := app.readPage(w, r)
	if !ok {
		return
	}

	comments, err := app.store.Admin.GetComments(r.Context(), filter, page)
	app.sendList(w, r, comments, err)
}

// adminRemoveCommentHandler godoc
//
//	@Summary		Remove a comment
//	@Description	Hides the comment from everyone, and resolves the open reports about it
//	@Tags			Admin
//	@Accept			json
//	@Produce		json
//	@Param			commentID	path	int	true	"Comment ID"
//	@Param			payload	body	ReasonPayload	true	"Why"
//	@Success		200	{object}	map[string]string
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		409	{object}	error	"Already removed"
//	@Failure		500	{object}	error
//	@Security		AdminAuth
//	@Router			/admin/comments/{commentID}/remove [post]
func (app *application) adminRemoveCommentHandler(w http.ResponseWriter, r *http.Request) {
	app.removeContent(w, r, "comment", app.store.Admin.RemoveComment)
}

type removeFunc func(ctx context.Context, id int64, reason string, entry store.AuditEntry) error

// removeContent does the same steps for a post and a comment.
func (app *application) removeContent(w http.ResponseWriter, r *http.Request, kind string, remove removeFunc) {
	id, ok := app.readID(w, r, kind+"ID", kind)
	if !ok {
		return
	}

	var payload ReasonPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	entry := app.audit(r, kind+".remove", kind, strconv.FormatInt(id, 10), map[string]any{"reason": payload.Reason})

	err := remove(r.Context(), id, payload.Reason, entry)
	if errors.Is(err, store.ErrConflict) {
		app.conflictResponse(w, r, errors.New("this "+kind+" was already removed"))
		return
	}
	if err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	app.sendMessage(w, r, kind+" removed")
}

func (app *application) readContentFilter(w http.ResponseWriter, r *http.Request) (store.ContentFilter, bool) {
	filter := store.ContentFilter{Search: r.URL.Query().Get("search")}

	status, ok := app.readChoice(w, r, "status", "visible", "removed")
	if !ok {
		return filter, false
	}
	filter.Status = status

	if v := r.URL.Query().Get("user_id"); v != "" {
		userID, err := strconv.ParseInt(v, 10, 64)
		if err != nil || userID < 1 {
			app.badRequestResponse(w, r, errors.New("user_id must be a number"))
			return filter, false
		}
		filter.UserID = userID
	}

	return filter, true
}
