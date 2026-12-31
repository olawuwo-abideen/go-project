package chat

import (
	"sync"
	"testing"
	"time"
)

func TestTicketWorksOnce(t *testing.T) {
	h := NewHub()
	code, err := h.NewTicket(7, "s1")
	if err != nil {
		t.Fatal(err)
	}

	if userID, sessionID, ok := h.UseTicket(code); !ok || userID != 7 || sessionID != "s1" {
		t.Fatalf("first use: got %d %q %v", userID, sessionID, ok)
	}
	if _, _, ok := h.UseTicket(code); ok {
		t.Error("the ticket worked twice")
	}
}

func TestExpiredTicket(t *testing.T) {
	h := NewHub()
	h.tickets["old"] = ticket{userID: 1, expiresAt: time.Now().Add(-time.Second)}

	if _, _, ok := h.UseTicket("old"); ok {
		t.Error("an expired ticket worked")
	}
}

func TestSendToOnlyReachesThatUser(t *testing.T) {
	h := NewHub()
	john, mary := NewClient(1, "a"), NewClient(2, "b")
	h.Add(john)
	h.Add(mary)

	h.SendTo("hi", 2, 99) // 99 is offline

	if len(mary.send) != 1 || len(john.send) != 0 {
		t.Errorf("mary got %d, john got %d", len(mary.send), len(john.send))
	}
}

func TestSlowClientIsStopped(t *testing.T) {
	h := NewHub()
	c := NewClient(1, "a")
	h.Add(c)

	for range sendBuffer + 1 {
		h.SendTo("hi", 1)
	}

	select {
	case <-c.Done():
	default:
		t.Error("a full connection should be stopped")
	}
}

func TestTooManyConnections(t *testing.T) {
	h := NewHub()
	for range maxClientsPerUser {
		if !h.Add(NewClient(1, "a")) {
			t.Fatal("refused too early")
		}
	}
	if h.Add(NewClient(1, "a")) {
		t.Error("one user got too many connections")
	}
}

// Run with -race: people join, leave and get messages at the same time.
func TestManyAtOnce(t *testing.T) {
	h := NewHub()
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := NewClient(int64(i%5), "a")
			if h.Add(c) {
				h.SendTo("hi", 0, 1, 2, 3, 4)
				h.StopUser(int64(i % 5))
				h.Remove(c)
			}
		}()
	}
	wg.Wait()

	if len(h.clients) != 0 {
		t.Errorf("%d users left behind", len(h.clients))
	}
}
