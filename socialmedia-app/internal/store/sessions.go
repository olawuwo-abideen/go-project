package store

import (
	"context"
	"database/sql"
	"time"
)

type SessionStore struct {
	db *sql.DB
}

// Create saves a new login and clears out the user's expired ones.
func (s *SessionStore) Create(ctx context.Context, sessionID string, userID int64, exp time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = $1 AND expiry <= $2`, userID, time.Now()); err != nil {
		return err
	}

	query := `INSERT INTO sessions (id, user_id, expiry) VALUES ($1, $2, $3)`
	_, err := s.db.ExecContext(ctx, query, sessionID, userID, time.Now().Add(exp))
	return err
}

// IsValid reports whether the session still exists and hasn't expired,
// and the user isn't suspended or banned.
func (s *SessionStore) IsValid(ctx context.Context, sessionID string, userID int64) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	query := `
		SELECT EXISTS (
			SELECT 1 FROM sessions s
			JOIN users u ON u.id = s.user_id
			WHERE s.id = $1 AND s.user_id = $2 AND s.expiry > $3
				AND u.banned_at IS NULL AND (u.suspended_until IS NULL OR u.suspended_until <= $3)
		)
	`

	var valid bool
	err := s.db.QueryRowContext(ctx, query, sessionID, userID, time.Now()).Scan(&valid)
	return valid, err
}

// Delete logs out one device.
func (s *SessionStore) Delete(ctx context.Context, sessionID string) error {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id = $1`, sessionID)
	return err
}
