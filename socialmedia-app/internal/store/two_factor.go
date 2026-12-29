package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var ErrTwoFactorLocked = errors.New("too many wrong codes, try again later")

const (
	maxTwoFactorFailures = 5
	twoFactorLockTime    = 15 * time.Minute
)

type TwoFactorStore struct {
	db *sql.DB
}

func (s *TwoFactorStore) IsEnabled(ctx context.Context, userID int64) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	var enabled bool
	err := s.db.QueryRowContext(ctx, `SELECT two_factor_enabled FROM users WHERE id = $1`, userID).Scan(&enabled)
	return enabled, err
}

// SaveSecret stores the secret, but 2FA stays off until Enable is called.
func (s *TwoFactorStore) SaveSecret(ctx context.Context, userID int64, secret string) error {
	query := `UPDATE users SET two_factor_secret = $2 WHERE id = $1 AND two_factor_enabled = false`

	return s.updateOne(ctx, ErrConflict, query, userID, secret)
}

func (s *TwoFactorStore) Enable(ctx context.Context, userID int64) error {
	query := `UPDATE users SET two_factor_enabled = true, updated_at = NOW() WHERE id = $1 AND two_factor_enabled = false`

	return s.updateOne(ctx, ErrConflict, query, userID)
}

func (s *TwoFactorStore) Disable(ctx context.Context, userID int64) error {
	query := `
		UPDATE users
		SET two_factor_enabled = false, two_factor_secret = NULL, updated_at = NOW()
		WHERE id = $1 AND two_factor_enabled = true
	`

	return s.updateOne(ctx, ErrConflict, query, userID)
}

// StartAttempt counts one attempt and returns the secret to check the code against.
// The 5th wrong attempt in a row locks 2FA for 15 minutes.
func (s *TwoFactorStore) StartAttempt(ctx context.Context, userID int64) (string, error) {
	query := `
		UPDATE users
		SET two_factor_failures = CASE WHEN two_factor_locked_until IS NULL THEN two_factor_failures + 1 ELSE 1 END,
			two_factor_locked_until = CASE
				WHEN two_factor_locked_until IS NULL AND two_factor_failures + 1 >= $2 THEN $3::timestamptz
				ELSE NULL
			END
		WHERE id = $1 AND (two_factor_locked_until IS NULL OR two_factor_locked_until <= $4)
		RETURNING COALESCE(two_factor_secret, '')
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	now := time.Now()

	var secret string
	err := s.db.QueryRowContext(ctx, query, userID, maxTwoFactorFailures, now.Add(twoFactorLockTime), now).Scan(&secret)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrTwoFactorLocked
	}

	return secret, err
}

// FinishAttempt records a correct code. step is the 30-second window the code
// belongs to, and each one is only accepted once, so a code can't be reused.
func (s *TwoFactorStore) FinishAttempt(ctx context.Context, userID, step int64) error {
	query := `
		UPDATE users
		SET two_factor_last_step = $2, two_factor_failures = 0, two_factor_locked_until = NULL
		WHERE id = $1 AND two_factor_last_step < $2
	`

	return s.updateOne(ctx, ErrInvalidCode, query, userID, step)
}

// updateOne runs the query and returns noRowsErr if it didn't change anything.
func (s *TwoFactorStore) updateOne(ctx context.Context, noRowsErr error, query string, args ...any) error {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}

	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return noRowsErr
	}

	return nil
}
