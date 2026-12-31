package main

import (
	"net/http"
	"strings"

	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

// sendAttachmentHandler godoc
//
//	@Summary		Send a file in a chat
//	@Description	Sends a message with a JPEG, PNG, WebP or PDF of up to 10 MB. The other person gets it live, like any message.
//	@Tags			Chat
//	@Accept			multipart/form-data
//	@Produce		json
//	@Param			conversationID	path		int		true	"Conversation ID"
//	@Param			file			formData	file	true	"File"
//	@Param			content			formData	string	false	"Text to go with it"
//	@Param			client_id		formData	string	false	"Stops the same message being saved twice"
//	@Success		201				{object}	store.Message
//	@Failure		400				{object}	error
//	@Failure		401				{object}	error
//	@Failure		403				{object}	error	"You can't message this user"
//	@Failure		404				{object}	error
//	@Failure		429				{object}	error
//	@Failure		500				{object}	error
//	@Failure		503				{object}	error	"S3 is not set up"
//	@Security		ApiKeyAuth
//	@Router			/conversations/{conversationID}/attachments [post]
func (app *application) sendAttachmentHandler(w http.ResponseWriter, r *http.Request) {
	conversationID, ok := app.readID(w, r, "conversationID", "conversation")
	if !ok {
		return
	}

	ctx := r.Context()
	userID := getUserFromContext(r).ID

	fail := func(err error) {
		status, text := app.chatError(err)
		writeJSONError(w, status, text)
	}

	// Check before accepting 10 MB from someone who can't send it. SendMessage checks again.
	members, err := app.store.Conversations.GetReachableMembers(ctx, conversationID, userID)
	if err == nil && len(members) == 0 {
		err = store.ErrCannotMessage
	}
	if err == nil {
		err = app.checkCanSend(ctx, userID)
	}
	if err != nil {
		fail(err)
		return
	}

	file, ok := app.readUpload(w, r, attachmentUpload)
	if !ok {
		return
	}

	content := strings.TrimSpace(r.FormValue("content"))
	clientID := r.FormValue("client_id")
	if err := checkMessageText(content, clientID); err != nil {
		fail(err)
		return
	}

	key := file.key("chat-files", conversationID)
	if err := app.images.Upload(ctx, key, file.contentType, file.data); err != nil {
		app.internalServerError(w, r, err)
		return
	}

	message := &store.Message{
		ConversationID: conversationID,
		SenderID:       userID,
		Content:        content,
		ClientID:       clientID,
		Attachment: &store.Attachment{
			URL:  store.FileKey(key),
			Name: file.name,
			Type: file.contentType,
			Size: int64(len(file.data)),
		},
	}
	err = app.saveAndDeliver(ctx, message)

	// It wasn't saved, or this client_id was already sent with an earlier copy of the file
	if err != nil || message.Attachment == nil || message.Attachment.URL != store.FileKey(key) {
		app.deleteImages([]string{key})
	}
	if err != nil {
		fail(err)
		return
	}

	if err := app.jsonResponse(w, http.StatusCreated, message); err != nil {
		app.internalServerError(w, r, err)
	}
}
