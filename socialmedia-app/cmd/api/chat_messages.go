package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

var (
	errEmptyMessage    = errors.New("the message is empty")
	errLongMessage     = errors.New("the message is too long")
	errLongClientID    = errors.New("client_id can have up to 64 characters")
	errUnknownEvent    = errors.New("unknown event type")
	errBadText         = errors.New("the message has a character that can't be saved")
	errMessagesOff     = errors.New("this feature is turned off at the moment")
	errTooManyMessages = errors.New("you are sending too fast, please wait a moment")
)

type SendMessagePayload struct {
	Content string `json:"content" validate:"required,max=2000" example:"Hi Mary"`
	// Optional. Your app makes a new one for each message, such as a UUID, and uses
	// the same one if it has to send that message again.
	ClientID string `json:"client_id" validate:"max=64" example:"0b8f6c1e"`
}

type MarkReadPayload struct {
	MessageID int64 `json:"message_id" validate:"required,min=1" example:"90"`
}

// sendMessageHandler godoc
//
//	@Summary		Send a message
//	@Description	Saves the message, then sends it live to the other person if they are online. This does the same as message.send on the WebSocket.
//	@Tags			Chat
//	@Accept			json
//	@Produce		json
//	@Param			conversationID	path		int					true	"Conversation ID"
//	@Param			payload			body		SendMessagePayload	true	"Message"
//	@Success		201				{object}	store.Message
//	@Failure		400				{object}	error
//	@Failure		401				{object}	error
//	@Failure		403				{object}	error	"You can't message this user"
//	@Failure		404				{object}	error
//	@Failure		429				{object}	error
//	@Failure		500				{object}	error
//	@Security		ApiKeyAuth
//	@Router			/conversations/{conversationID}/messages [post]
func (app *application) sendMessageHandler(w http.ResponseWriter, r *http.Request) {
	conversationID, ok := app.readID(w, r, "conversationID", "conversation")
	if !ok {
		return
	}

	var payload SendMessagePayload
	if err := readJSON(w, r, &payload); err != nil {
		app.badRequestResponse(w, r, err)
		return
	}

	message, err := app.sendChatMessage(r.Context(), getUserFromContext(r).ID, conversationID, payload)
	if err != nil {
		status, text := app.chatError(err)
		writeJSONError(w, status, text)
		return
	}

	if err := app.jsonResponse(w, http.StatusCreated, message); err != nil {
		app.internalServerError(w, r, err)
	}
}

// getMessagesHandler godoc
//
//	@Summary		Get messages
//	@Description	Newest first. To load older ones, send the ID of the oldest message you have as "before".
//	@Tags			Chat
//	@Produce		json
//	@Param			conversationID	path		int	true	"Conversation ID"
//	@Param			before			query		int	false	"Only messages older than this message ID"
//	@Param			limit			query		int	false	"1 to 20 (default 20)"
//	@Success		200				{array}		store.Message
//	@Failure		400				{object}	error
//	@Failure		401				{object}	error
//	@Failure		404				{object}	error
//	@Failure		500				{object}	error
//	@Security		ApiKeyAuth
//	@Router			/conversations/{conversationID}/messages [get]
func (app *application) getMessagesHandler(w http.ResponseWriter, r *http.Request) {
	conversationID, ok := app.readID(w, r, "conversationID", "conversation")
	if !ok {
		return
	}
	page, ok := app.readPage(w, r)
	if !ok {
		return
	}

	var before int64
	if v := r.URL.Query().Get("before"); v != "" {
		var err error
		before, err = strconv.ParseInt(v, 10, 64)
		if err != nil || before < 1 {
			app.badRequestResponse(w, r, errors.New("before must be a message ID"))
			return
		}
	}

	ctx := r.Context()
	userID := getUserFromContext(r).ID

	// Otherwise someone who isn't in the chat would get an empty list and not a 404
	if _, err := app.store.Conversations.GetReachableMembers(ctx, conversationID, userID); err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	messages, err := app.store.Conversations.GetMessages(ctx, conversationID, userID, before, page.Limit)
	app.sendList(w, r, messages, err)
}

// markConversationReadHandler godoc
//
//	@Summary		Mark messages as read
//	@Description	Marks everything up to this message as read, and tells the other person
//	@Tags			Chat
//	@Accept			json
//	@Param			conversationID	path	int				true	"Conversation ID"
//	@Param			payload			body	MarkReadPayload	true	"The newest message you have seen"
//	@Success		204				"Done"
//	@Failure		400				{object}	error
//	@Failure		401				{object}	error
//	@Failure		404				{object}	error
//	@Failure		500				{object}	error
//	@Security		ApiKeyAuth
//	@Router			/conversations/{conversationID}/read [post]
func (app *application) markConversationReadHandler(w http.ResponseWriter, r *http.Request) {
	conversationID, ok := app.readID(w, r, "conversationID", "conversation")
	if !ok {
		return
	}

	var payload MarkReadPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	if err := app.markChatRead(r.Context(), getUserFromContext(r).ID, conversationID, payload.MessageID); err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// sendChatMessage saves a message, then tells everyone who is online. The REST
// endpoint and the WebSocket both use it, so they follow the same rules.
func (app *application) sendChatMessage(ctx context.Context, userID, conversationID int64, payload SendMessagePayload) (*store.Message, error) {
	payload.Content = strings.TrimSpace(payload.Content)
	if payload.Content == "" {
		return nil, errEmptyMessage
	}
	if err := checkMessageText(payload.Content, payload.ClientID); err != nil {
		return nil, err
	}
	if err := app.checkCanSend(ctx, userID); err != nil {
		return nil, err
	}

	message := &store.Message{
		ConversationID: conversationID,
		SenderID:       userID,
		Content:        payload.Content,
		ClientID:       payload.ClientID,
	}
	if err := app.saveAndDeliver(ctx, message); err != nil {
		return nil, err
	}

	return message, nil
}

// checkMessageText checks the text of a message. It can be empty when there is a file.
func checkMessageText(content, clientID string) error {
	switch text := content + clientID; {
	case strings.ContainsRune(text, 0) || !utf8.ValidString(text):
		return errBadText // PostgreSQL can't save these characters
	case utf8.RuneCountInString(content) > 2000:
		return errLongMessage
	case utf8.RuneCountInString(clientID) > 64:
		return errLongClientID
	}

	return nil
}

// checkCanSend stops people sending too fast, or while messages are turned off.
func (app *application) checkCanSend(ctx context.Context, userID int64) error {
	if allow, _ := app.messageLimiter.Allow(strconv.FormatInt(userID, 10)); !allow {
		return errTooManyMessages
	}

	enabled, err := app.store.Admin.IsFeatureEnabled(ctx, "messages")
	if err != nil {
		return err
	}
	if !enabled {
		return errMessagesOff
	}

	return nil
}

// saveAndDeliver saves the message, then sends it to everyone who is online.
func (app *application) saveAndDeliver(ctx context.Context, message *store.Message) error {
	recipients, err := app.store.Conversations.SendMessage(ctx, message)
	if err != nil {
		return err
	}

	// The sender's devices get the client_id, so the app can match it to the
	// message it is already showing. The other person doesn't need it.
	app.chatHub.SendTo(ChatEventOut{Type: eventMessageNew, Message: message}, message.SenderID)

	forOthers := *message
	forOthers.ClientID = ""
	app.chatHub.SendTo(ChatEventOut{Type: eventMessageNew, Message: &forOthers}, recipients...)

	return nil
}

// markChatRead saves how far someone has read, then tells the other person and
// the reader's own other devices.
func (app *application) markChatRead(ctx context.Context, userID, conversationID, messageID int64) error {
	if err := app.store.Conversations.MarkRead(ctx, conversationID, userID, messageID); err != nil {
		return err
	}

	others, err := app.store.Conversations.GetReachableMembers(ctx, conversationID, userID)
	if err != nil {
		return err
	}

	app.chatHub.SendTo(ChatEventOut{
		Type:           eventMessageRead,
		ConversationID: conversationID,
		UserID:         userID,
		MessageID:      messageID,
	}, append(others, userID)...)

	return nil
}

// sendTyping only passes the event on. Nothing is saved.
func (app *application) sendTyping(ctx context.Context, userID, conversationID int64) error {
	others, err := app.store.Conversations.GetReachableMembers(ctx, conversationID, userID)
	if err != nil {
		return err
	}

	app.chatHub.SendTo(ChatEventOut{Type: eventTyping, ConversationID: conversationID, UserID: userID}, others...)
	return nil
}

// chatError turns an error into a status and a message that are safe to show.
func (app *application) chatError(err error) (int, string) {
	switch {
	case errors.Is(err, errUnknownEvent), errors.Is(err, errBadText), errors.Is(err, errEmptyMessage),
		errors.Is(err, errLongMessage), errors.Is(err, errLongClientID):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, store.ErrCannotMessage):
		return http.StatusForbidden, err.Error()
	case errors.Is(err, store.ErrNotFound):
		return http.StatusNotFound, "not found"
	case errors.Is(err, errTooManyMessages):
		return http.StatusTooManyRequests, err.Error()
	case errors.Is(err, errMessagesOff):
		return http.StatusServiceUnavailable, err.Error()
	default:
		app.logger.Errorw("chat error", "error", err)
		return http.StatusInternalServerError, "the server encountered a problem"
	}
}
