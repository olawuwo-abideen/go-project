package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/coder/websocket"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/chat"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/env"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

// The kinds of event that go over the WebSocket.
const (
	eventConnected    = "connected"        // server -> app: you're online
	eventMessageSend  = "message.send"     // app -> server: send this message
	eventMessageNew   = "message.new"      // server -> app: a message arrived, or yours was saved
	eventMessageRead  = "message.read"     // both ways: everything up to message_id was read
	eventTyping       = "typing"           // both ways: someone is typing
	eventNotification = "notification.new" // server -> app: a like, comment or follow
	eventError        = "error"            // server -> app: your last event didn't work
)

const (
	socketPath         = "/v1/ws"
	socketMaxBytes     = 32 * 1024
	socketWriteTimeout = 10 * time.Second
	socketCheckEvery   = 30 * time.Second
)

// ChatEventIn is what the app sends to us.
type ChatEventIn struct {
	Type           string `json:"type"`
	ConversationID int64  `json:"conversation_id"`
	Content        string `json:"content"`    // message.send
	ClientID       string `json:"client_id"`  // message.send
	MessageID      int64  `json:"message_id"` // message.read
}

// ChatEventOut is what we send to the app.
type ChatEventOut struct {
	Type           string              `json:"type"`
	ConversationID int64               `json:"conversation_id,omitempty"`
	UserID         int64               `json:"user_id,omitempty"` // who is typing, or who read it
	MessageID      int64               `json:"message_id,omitempty"`
	Message        *store.Message      `json:"message,omitempty"`
	Notification   *store.Notification `json:"notification,omitempty"`
	ClientID       string              `json:"client_id,omitempty"` // which message the error is about
	Error          string              `json:"error,omitempty"`
}

type SocketTicketResponse struct {
	Ticket    string `json:"ticket"`
	ExpiresIn int    `json:"expires_in"` // seconds
}

// createSocketTicketHandler godoc
//
//	@Summary		Get a WebSocket ticket
//	@Description	Use it within 30 seconds to open /ws?ticket=... It only works once.
//	@Tags			Chat
//	@Produce		json
//	@Success		201	{object}	SocketTicketResponse
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/ws/ticket [post]
func (app *application) createSocketTicketHandler(w http.ResponseWriter, r *http.Request) {
	sessionID, _ := r.Context().Value(sessionCtx).(string)

	ticket, err := app.chatHub.NewTicket(getUserFromContext(r).ID, sessionID)
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	res := SocketTicketResponse{Ticket: ticket, ExpiresIn: int(chat.TicketExp.Seconds())}
	if err := app.jsonResponse(w, http.StatusCreated, res); err != nil {
		app.internalServerError(w, r, err)
	}
}

// socketHandler godoc
//
//	@Summary		Open the live chat connection
//	@Description	This is a WebSocket, so it can't be tried from this page. Use Postman or your app: ws://localhost:8080/v1/ws?ticket=...
//	@Tags			Chat
//	@Param			ticket	query	string	true	"From POST /ws/ticket"
//	@Success		101		"Connected"
//	@Failure		401		{object}	error
//	@Router			/ws [get]
func (app *application) socketHandler(w http.ResponseWriter, r *http.Request) {
	userID, sessionID, ok := app.chatHub.UseTicket(r.URL.Query().Get("ticket"))
	if !ok {
		app.unauthorizedErrorResponse(w, r, errors.New("the WebSocket ticket is wrong, used or expired"))
		return
	}

	client := chat.NewClient(userID, sessionID)

	// They may have logged out after getting the ticket
	if !app.socketSessionIsValid(r.Context(), client) {
		app.unauthorizedErrorResponse(w, r, errors.New("session has ended"))
		return
	}

	// Only our own website may connect from a browser. Mobile apps and Postman
	// don't send an origin, and they still need a ticket.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: allowedSocketOrigins()})
	if err != nil {
		app.logger.Warnw("websocket not opened", "error", err)
		return // Accept has already sent the error
	}
	conn.SetReadLimit(socketMaxBytes)

	if !app.chatHub.Add(client) {
		conn.Close(websocket.StatusPolicyViolation, "too many connections")
		return
	}
	defer app.chatHub.Remove(client)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// One goroutine writes and this one reads, until either of them stops
	go app.writeSocket(ctx, conn, client)

	client.Send(ChatEventOut{Type: eventConnected, UserID: userID})
	app.readSocket(ctx, conn, client)
	client.Stop("closed")
	conn.CloseNow()
}

// readSocket handles each event the app sends, one at a time.
func (app *application) readSocket(ctx context.Context, conn *websocket.Conn, client *chat.Client) {
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return // they disconnected
		}

		var event ChatEventIn
		if err := json.Unmarshal(data, &event); err != nil {
			client.Send(ChatEventOut{Type: eventError, Error: "the event must be JSON"})
			continue
		}

		// Someone who logged out or was banned can't do anything more
		if !app.socketSessionIsValid(ctx, client) {
			client.Stop("session has ended")
			return
		}

		// The normal rate limiter only counts requests, and this is all one request
		err = errTooManyMessages
		if allow, _ := app.socketLimiter.Allow(strconv.FormatInt(client.UserID, 10)); allow {
			err = app.handleChatEvent(ctx, client.UserID, event)
		}
		if err != nil {
			_, message := app.chatError(err)
			client.Send(ChatEventOut{
				Type:           eventError,
				ConversationID: event.ConversationID,
				ClientID:       event.ClientID,
				Error:          message,
			})
		}
	}
}

// writeSocket sends the waiting events. It also checks every 30 seconds that the
// app is still there and still logged in.
func (app *application) writeSocket(ctx context.Context, conn *websocket.Conn, client *chat.Client) {
	ticker := time.NewTicker(socketCheckEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return

		case <-client.Done():
			conn.Close(websocket.StatusPolicyViolation, client.Reason())
			return

		case data := <-client.Outgoing():
			writeCtx, cancel := context.WithTimeout(ctx, socketWriteTimeout)
			err := conn.Write(writeCtx, websocket.MessageText, data)
			cancel()
			if err != nil {
				conn.CloseNow()
				return
			}

		case <-ticker.C:
			if !app.socketSessionIsValid(ctx, client) {
				client.Stop("session has ended")
				continue
			}

			pingCtx, cancel := context.WithTimeout(ctx, socketWriteTimeout)
			err := conn.Ping(pingCtx)
			cancel()
			if err != nil {
				conn.CloseNow()
				return
			}
		}
	}
}

func (app *application) handleChatEvent(ctx context.Context, userID int64, event ChatEventIn) error {
	switch event.Type {
	case eventMessageSend:
		_, err := app.sendChatMessage(ctx, userID, event.ConversationID, SendMessagePayload{
			Content:  event.Content,
			ClientID: event.ClientID,
		})
		return err

	case eventMessageRead:
		return app.markChatRead(ctx, userID, event.ConversationID, event.MessageID)

	case eventTyping:
		return app.sendTyping(ctx, userID, event.ConversationID)

	default:
		return errUnknownEvent
	}
}

func (app *application) socketSessionIsValid(ctx context.Context, client *chat.Client) bool {
	valid, err := app.store.Sessions.IsValid(ctx, client.SessionID, client.UserID)
	if err != nil {
		if ctx.Err() == nil {
			app.logger.Errorw("error checking websocket session", "error", err)
		}
		return false
	}

	return valid
}

// allowedSocketOrigins is the same website that CORS allows.
func allowedSocketOrigins() []string {
	u, err := url.Parse(env.GetString("CORS_ALLOWED_ORIGIN", "http://localhost:5174"))
	if err != nil || u.Host == "" {
		return nil
	}

	return []string{u.Host}
}

// skipForSocket leaves a middleware out for the WebSocket. We need it for the
// 60 second timeout, because a chat connection stays open for hours.
func skipForSocket(middleware func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		wrapped := middleware(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == socketPath {
				next.ServeHTTP(w, r)
				return
			}
			wrapped.ServeHTTP(w, r)
		})
	}
}
