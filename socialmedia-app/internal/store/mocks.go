package store

import (
	"context"
	"database/sql"
	"time"
)

func NewMockStore() Storage {
	return Storage{
		Users:         &MockUserStore{},
		Sessions:      &MockSessionStore{},
		Relationships: &MockRelationshipStore{},
	}
}

type MockUserStore struct{}

func (m *MockUserStore) Create(ctx context.Context, tx *sql.Tx, u *User) error {
	return nil
}

func (m *MockUserStore) GetByID(ctx context.Context, userID int64) (*User, error) {
	return &User{ID: userID}, nil
}

func (m *MockUserStore) GetByEmail(context.Context, string) (*User, error) {
	return &User{}, nil
}

func (m *MockUserStore) CreateAndInvite(ctx context.Context, user *User, token string, exp time.Duration) error {
	return nil
}

func (m *MockUserStore) Activate(ctx context.Context, t string) error {
	return nil
}

func (m *MockUserStore) Delete(ctx context.Context, id int64) error {
	return nil
}

func (m *MockUserStore) RenewInvitation(ctx context.Context, email, hashedToken string, exp time.Duration) (*User, error) {
	return &User{}, nil
}

func (m *MockUserStore) CreatePasswordReset(ctx context.Context, email, hashedToken string, exp time.Duration) (*User, error) {
	return &User{}, nil
}

func (m *MockUserStore) ResetPassword(ctx context.Context, token, newPassword string) error {
	return nil
}

type MockSessionStore struct{}

func (m *MockSessionStore) Create(ctx context.Context, sessionID string, userID int64, exp time.Duration) error {
	return nil
}

func (m *MockSessionStore) IsValid(ctx context.Context, sessionID string, userID int64) (bool, error) {
	return true, nil
}

func (m *MockSessionStore) Delete(ctx context.Context, sessionID string) error {
	return nil
}

// MockRelationshipStore only needs Get. The embedded interface covers the
// other functions, which the tests never call.
type MockRelationshipStore struct {
	relationshipFuncs
}

type relationshipFuncs interface {
	Block(ctx context.Context, blockerID, blockedID int64) error
	Unblock(ctx context.Context, blockerID, blockedID int64) error
	GetBlocked(ctx context.Context, userID int64, page Page) ([]Author, error)
	SetPrivate(ctx context.Context, userID int64, private bool) error
	RequestFollow(ctx context.Context, requesterID, targetID int64) error
	GetFollowRequests(ctx context.Context, userID int64, page Page) ([]Author, error)
	AcceptFollowRequest(ctx context.Context, userID, requesterID int64) error
	DeleteFollowRequest(ctx context.Context, requesterID, targetID int64) error
}

func (m *MockRelationshipStore) Get(ctx context.Context, viewerID, userID int64) (Relationship, error) {
	return Relationship{CanSeePosts: true, FollowStatus: FollowStatusNone}, nil
}
