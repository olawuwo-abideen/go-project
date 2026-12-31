package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

type UnreadCountResponse struct {
	UnreadCount int `json:"unread_count"`
}

// Pointers, so we can tell "turn it off" from "not sent"
type UpdateNotificationPreferencesPayload struct {
	Likes    *bool `json:"likes,omitempty" example:"false"`
	Comments *bool `json:"comments,omitempty" example:"true"`
	Follows  *bool `json:"follows,omitempty" example:"true"`
}

// getNotificationsHandler godoc
//
//	@Summary		Get my notifications
//	@Description	Newest first
//	@Tags			Notifications
//	@Produce		json
//	@Param			unread	query	bool	false	"Only the ones I haven't read"
//	@Param			limit	query	int	false	"1 to 20 (default 20)"
//	@Param			offset	query	int	false	"Number to skip"
//	@Success		200	{array}	store.Notification
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/notifications [get]
func (app *application) getNotificationsHandler(w http.ResponseWriter, r *http.Request) {
	page, ok := app.readPage(w, r)
	if !ok {
		return
	}

	unreadOnly := false
	if v := r.URL.Query().Get("unread"); v != "" {
		var err error
		if unreadOnly, err = strconv.ParseBool(v); err != nil {
			app.badRequestResponse(w, r, errors.New("unread must be true or false"))
			return
		}
	}

	list, err := app.store.Notifications.GetByUser(r.Context(), getUserFromContext(r).ID, unreadOnly, page)
	app.sendList(w, r, list, err)
}

// getUnreadCountHandler godoc
//
//	@Summary		Get my unread count
//	@Description	The number to show on the bell icon
//	@Tags			Notifications
//	@Produce		json
//	@Success		200	{object}	UnreadCountResponse
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/notifications/unread-count [get]
func (app *application) getUnreadCountHandler(w http.ResponseWriter, r *http.Request) {
	count, err := app.store.Notifications.CountUnread(r.Context(), getUserFromContext(r).ID)
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	if err := app.jsonResponse(w, http.StatusOK, UnreadCountResponse{UnreadCount: count}); err != nil {
		app.internalServerError(w, r, err)
	}
}

// getNotificationHandler godoc
//
//	@Summary		Get one notification
//	@Description	This does not mark it as read
//	@Tags			Notifications
//	@Produce		json
//	@Param			notificationID	path	int	true	"Notification ID"
//	@Success		200	{object}	store.Notification
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/notifications/{notificationID} [get]
func (app *application) getNotificationHandler(w http.ResponseWriter, r *http.Request) {
	notificationID, ok := app.readID(w, r, "notificationID", "notification")
	if !ok {
		return
	}

	app.sendNotification(w, r, notificationID)
}

// markNotificationReadHandler godoc
//
//	@Summary		Mark a notification as read
//	@Description	Doing it twice is fine
//	@Tags			Notifications
//	@Produce		json
//	@Param			notificationID	path	int	true	"Notification ID"
//	@Success		200	{object}	store.Notification
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/notifications/{notificationID}/read [patch]
func (app *application) markNotificationReadHandler(w http.ResponseWriter, r *http.Request) {
	notificationID, ok := app.readID(w, r, "notificationID", "notification")
	if !ok {
		return
	}

	if err := app.store.Notifications.MarkRead(r.Context(), notificationID, getUserFromContext(r).ID); err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	app.sendNotification(w, r, notificationID)
}

// markAllNotificationsReadHandler godoc
//
//	@Summary		Mark all notifications as read
//	@Description	Sets the unread count to 0
//	@Tags			Notifications
//	@Success		204	"Done"
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/notifications/read-all [post]
func (app *application) markAllNotificationsReadHandler(w http.ResponseWriter, r *http.Request) {
	if err := app.store.Notifications.MarkAllRead(r.Context(), getUserFromContext(r).ID); err != nil {
		app.internalServerError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// deleteNotificationHandler godoc
//
//	@Summary		Delete a notification
//	@Description	Only from your own list
//	@Tags			Notifications
//	@Param			notificationID	path	int	true	"Notification ID"
//	@Success		204	"Deleted"
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/notifications/{notificationID} [delete]
func (app *application) deleteNotificationHandler(w http.ResponseWriter, r *http.Request) {
	notificationID, ok := app.readID(w, r, "notificationID", "notification")
	if !ok {
		return
	}

	if err := app.store.Notifications.Delete(r.Context(), notificationID, getUserFromContext(r).ID); err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// clearNotificationsHandler godoc
//
//	@Summary		Clear my notifications
//	@Description	Deletes all of them, read or not
//	@Tags			Notifications
//	@Success		204	"Cleared"
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/notifications [delete]
func (app *application) clearNotificationsHandler(w http.ResponseWriter, r *http.Request) {
	if err := app.store.Notifications.DeleteAll(r.Context(), getUserFromContext(r).ID); err != nil {
		app.internalServerError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// getNotificationPreferencesHandler godoc
//
//	@Summary		Get my notification settings
//	@Description	Everything is on until you change it
//	@Tags			Notifications
//	@Produce		json
//	@Success		200	{object}	store.NotificationPreferences
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/notifications/preferences [get]
func (app *application) getNotificationPreferencesHandler(w http.ResponseWriter, r *http.Request) {
	preferences, err := app.store.Notifications.GetPreferences(r.Context(), getUserFromContext(r).ID)
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	if err := app.jsonResponse(w, http.StatusOK, preferences); err != nil {
		app.internalServerError(w, r, err)
	}
}

// updateNotificationPreferencesHandler godoc
//
//	@Summary		Update my notification settings
//	@Description	Changes only the fields you send. Turning one off stops new notifications and keeps the old ones.
//	@Tags			Notifications
//	@Accept			json
//	@Produce		json
//	@Param			payload	body	UpdateNotificationPreferencesPayload	true	"Settings to change"
//	@Success		200	{object}	store.NotificationPreferences
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/notifications/preferences [patch]
func (app *application) updateNotificationPreferencesHandler(w http.ResponseWriter, r *http.Request) {
	var payload UpdateNotificationPreferencesPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	if payload == (UpdateNotificationPreferencesPayload{}) {
		app.badRequestResponse(w, r, errors.New("send at least one setting to change"))
		return
	}

	preferences, err := app.store.Notifications.UpdatePreferences(r.Context(), getUserFromContext(r).ID, store.NotificationPreferencesUpdate{
		Likes:    payload.Likes,
		Comments: payload.Comments,
		Follows:  payload.Follows,
	})
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	if err := app.jsonResponse(w, http.StatusOK, preferences); err != nil {
		app.internalServerError(w, r, err)
	}
}

func (app *application) sendNotification(w http.ResponseWriter, r *http.Request, notificationID int64) {
	notification, err := app.store.Notifications.GetByID(r.Context(), notificationID, getUserFromContext(r).ID)
	if err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	if err := app.jsonResponse(w, http.StatusOK, notification); err != nil {
		app.internalServerError(w, r, err)
	}
}

// notify saves a notification and sends it live if they are online.
//
// It never returns an error. If it goes wrong, the like or comment has still
// worked, so the person who made it shouldn't see a failure.
func (app *application) notify(ctx context.Context, n store.NewNotification) {
	// Finish even if the person closes the app straight after tapping "like"
	ctx = context.WithoutCancel(ctx)

	notification, err := app.store.Notifications.Create(ctx, n)
	if err != nil {
		app.logger.Errorw("error creating notification", "type", n.Type, "error", err)
		return
	}
	if notification == nil {
		return
	}

	app.chatHub.SendTo(ChatEventOut{Type: eventNotification, Notification: notification}, n.UserID)
}
