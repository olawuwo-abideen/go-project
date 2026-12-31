package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/lib/pq"
)

// In the followers table, user_id is the person who follows,
// and follower_id is the person being followed.

type Follower struct {
	UserID     int64  `json:"user_id"`
	FollowerID int64  `json:"follower_id"`
	CreatedAt  string `json:"created_at"`
}

type FollowerStore struct {
	db *sql.DB
}

func (s *FollowerStore) Follow(ctx context.Context, followedID, userID int64) error {
	query := `
		INSERT INTO followers (user_id, follower_id) VALUES ($1, $2)
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	_, err := s.db.ExecContext(ctx, query, userID, followedID)

	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		switch pqErr.Code {
		case "23505": // already following
			return ErrConflict
		case "23503": // no such user
			return ErrNotFound
		}
	}

	return err
}

func (s *FollowerStore) Unfollow(ctx context.Context, followedID, userID int64) error {
	query := `
		DELETE FROM followers 
		WHERE user_id = $1 AND follower_id = $2
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	_, err := s.db.ExecContext(ctx, query, userID, followedID)
	return err
}

// GetFollowers returns the people who follow this user, newest first.
func (s *FollowerStore) GetFollowers(ctx context.Context, userID, viewerID int64, page Page) ([]Author, error) {
	query := `
		SELECT u.id, u.username, u.first_name, u.last_name, u.profile_image
		FROM followers f
		JOIN users u ON u.id = f.user_id
		WHERE f.follower_id = $1 AND NOT is_blocked($4, u.id)
		ORDER BY f.created_at DESC, u.id DESC
		LIMIT $2 OFFSET $3
	`

	return queryAuthors(ctx, s.db, query, userID, page.Limit, page.Offset, viewerID)
}

// GetFollowing returns the people this user follows, newest first.
func (s *FollowerStore) GetFollowing(ctx context.Context, userID, viewerID int64, page Page) ([]Author, error) {
	query := `
		SELECT u.id, u.username, u.first_name, u.last_name, u.profile_image
		FROM followers f
		JOIN users u ON u.id = f.follower_id
		WHERE f.user_id = $1 AND NOT is_blocked($4, u.id)
		ORDER BY f.created_at DESC, u.id DESC
		LIMIT $2 OFFSET $3
	`

	return queryAuthors(ctx, s.db, query, userID, page.Limit, page.Offset, viewerID)
}
