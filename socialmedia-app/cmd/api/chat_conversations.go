package main

import (
	"errors"
	"net/http"

	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

type CreateConversationPayload struct {
	UserID int64 `json:"user_id" validate:"required,min=1" example:"2"`
}

// createConversationHandler godoc
//
//	@Summary		Start a private chat
//	@Description	If you already have a chat with this person, you get that one back with a 200
//	@Tags			Chat
//	@Accept			json
//	@Produce		json
//	@Param			payload	body		CreateConversationPayload	true	"Who to chat with"
//	@Success		200		{object}	store.Conversation			"You already had this chat"
//	@Success		201		{object}	store.Conversation			"New chat"
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		404		{object}	error
//	@Failure		500		{object}	error
//	@Failure		503		{object}	error	"Messages are turned off"
//	@Security		ApiKeyAuth
//	@Router			/conversations [post]
func (app *application) createConversationHandler(w http.ResponseWriter, r *http.Request) {
	var payload CreateConversationPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	ctx := r.Context()
	userID := getUserFromContext(r).ID
	if payload.UserID == userID {
		app.badRequestResponse(w, r, errors.New("you can't start a chat with yourself"))
		return
	}

	// A blocked user looks the same as one who doesn't exist
	rel, err := app.store.Relationships.Get(ctx, userID, payload.UserID)
	if err == nil && rel.Blocked {
		err = store.ErrNotFound
	}
	if err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	conversationID, created, err := app.store.Conversations.OpenDirect(ctx, userID, payload.UserID)
	if err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	app.sendConversation(w, r, status, conversationID)
}

// getConversationsHandler godoc
//
//	@Summary		List my chats
//	@Description	The chat with the latest message is first. Each one has the last message and how many you haven't read.
//	@Tags			Chat
//	@Produce		json
//	@Param			limit	query		int	false	"1 to 20 (default 20)"
//	@Param			offset	query		int	false	"Number to skip"
//	@Success		200		{array}		store.Conversation
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		500		{object}	error
//	@Security		ApiKeyAuth
//	@Router			/conversations [get]
func (app *application) getConversationsHandler(w http.ResponseWriter, r *http.Request) {
	page, ok := app.readPage(w, r)
	if !ok {
		return
	}

	list, err := app.store.Conversations.GetByUser(r.Context(), getUserFromContext(r).ID, page)
	app.sendList(w, r, list, err)
}

// getConversationHandler godoc
//
//	@Summary		Get one chat
//	@Description	Only the people in the chat can see it
//	@Tags			Chat
//	@Produce		json
//	@Param			conversationID	path		int	true	"Conversation ID"
//	@Success		200				{object}	store.Conversation
//	@Failure		400				{object}	error
//	@Failure		401				{object}	error
//	@Failure		404				{object}	error
//	@Failure		500				{object}	error
//	@Security		ApiKeyAuth
//	@Router			/conversations/{conversationID} [get]
func (app *application) getConversationHandler(w http.ResponseWriter, r *http.Request) {
	conversationID, ok := app.readID(w, r, "conversationID", "conversation")
	if !ok {
		return
	}

	app.sendConversation(w, r, http.StatusOK, conversationID)
}

func (app *application) sendConversation(w http.ResponseWriter, r *http.Request, status int, conversationID int64) {
	conversation, err := app.store.Conversations.GetByID(r.Context(), conversationID, getUserFromContext(r).ID)
	if err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	if err := app.jsonResponse(w, status, conversation); err != nil {
		app.internalServerError(w, r, err)
	}
}
