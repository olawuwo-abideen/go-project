// Package chat keeps track of who is online and sends them live events.
// It knows nothing about the database or HTTP.
package chat

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"
)

const (
	// TicketExp is how long someone has to open the connection
	TicketExp = 30 * time.Second

	// One person can be connected on this many devices or tabs
	maxClientsPerUser = 10

	// Events waiting to go out on one connection. If it fills up, the connection
	// is too slow and gets closed. The app can reconnect and load what it missed.
	sendBuffer = 64
)

// Client is one open connection. A user has one for each device or tab.
type Client struct {
	UserID    int64
	SessionID string // the login it belongs to

	send   chan []byte
	done   chan struct{}
	once   sync.Once
	reason string
}

func NewClient(userID int64, sessionID string) *Client {
	return &Client{
		UserID:    userID,
		SessionID: sessionID,
		send:      make(chan []byte, sendBuffer),
		done:      make(chan struct{}),
	}
}

// Outgoing gives the events to write to the connection.
func (c *Client) Outgoing() <-chan []byte { return c.send }

// Done is closed when the connection has to end.
func (c *Client) Done() <-chan struct{} { return c.done }

// Reason says why it had to end. Only read it after Done is closed.
func (c *Client) Reason() string { return c.reason }

// Stop asks the connection to end. Calling it twice is fine.
func (c *Client) Stop(reason string) {
	c.once.Do(func() {
		c.reason = reason
		close(c.done)
	})
}

// Send queues an event for this connection only. It never waits, so one slow
// phone can't hold up everyone else.
func (c *Client) Send(event any) {
	data, err := json.Marshal(event)
	if err != nil {
		return // our own event types always work
	}
	c.queue(data)
}

func (c *Client) queue(data []byte) {
	select {
	case <-c.done:
	case c.send <- data:
	default:
		c.Stop("connection is too slow")
	}
}

type ticket struct {
	userID    int64
	sessionID string
	expiresAt time.Time
}

// Hub is the list of who is online. It lives in memory, so it only knows about
// connections to this server.
type Hub struct {
	mu      sync.RWMutex
	clients map[int64]map[*Client]struct{} // user ID -> their connections
	tickets map[string]ticket
}

func NewHub() *Hub {
	return &Hub{
		clients: make(map[int64]map[*Client]struct{}),
		tickets: make(map[string]ticket),
	}
}

// NewTicket makes a code that can open one connection.
func (h *Hub) NewTicket(userID int64, sessionID string) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	code := hex.EncodeToString(b)
	now := time.Now()

	h.mu.Lock()
	defer h.mu.Unlock()

	// Clear out the ones nobody used
	for old, t := range h.tickets {
		if now.After(t.expiresAt) {
			delete(h.tickets, old)
		}
	}
	h.tickets[code] = ticket{userID: userID, sessionID: sessionID, expiresAt: now.Add(TicketExp)}

	return code, nil
}

// UseTicket checks a ticket. It only works once.
func (h *Hub) UseTicket(code string) (userID int64, sessionID string, ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	t, ok := h.tickets[code]
	delete(h.tickets, code)
	if !ok || time.Now().After(t.expiresAt) {
		return 0, "", false
	}

	return t.userID, t.sessionID, true
}

// Add puts a connection in the list. It returns false if the user has too many.
func (h *Hub) Add(c *Client) bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	if len(h.clients[c.UserID]) >= maxClientsPerUser {
		return false
	}
	if h.clients[c.UserID] == nil {
		h.clients[c.UserID] = make(map[*Client]struct{})
	}
	h.clients[c.UserID][c] = struct{}{}

	return true
}

// Remove takes a connection out of the list.
func (h *Hub) Remove(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()

	delete(h.clients[c.UserID], c)
	if len(h.clients[c.UserID]) == 0 {
		delete(h.clients, c.UserID)
	}
}

// SendTo sends an event to every connection these users have. Anyone offline is skipped.
func (h *Hub) SendTo(event any, userIDs ...int64) {
	data, err := json.Marshal(event)
	if err != nil {
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	for _, userID := range userIDs {
		for c := range h.clients[userID] {
			c.queue(data)
		}
	}
}

// StopSession ends the connections of one login, for example after a logout.
func (h *Hub) StopSession(userID int64, sessionID string) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for c := range h.clients[userID] {
		if c.SessionID == sessionID {
			c.Stop("logged out")
		}
	}
}

// StopUser ends all of a user's connections, for example after a ban.
func (h *Hub) StopUser(userID int64) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for c := range h.clients[userID] {
		c.Stop("session has ended")
	}
}

// StopAll ends every connection when the server shuts down.
func (h *Hub) StopAll() {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for _, clients := range h.clients {
		for c := range clients {
			c.Stop("server is restarting")
		}
	}
}
