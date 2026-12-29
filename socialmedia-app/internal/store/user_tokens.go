package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"
)

// ErrTooSoon means an email was already sent to this user in the last minute.
var ErrTooSoon = errors.New("an email was sent recently")

const emailCooldown = time.Minute

// RenewInvitation replaces the verification token of a user who isn't active yet.
func (s *UserStore) RenewInvitation(ctx context.Context, email, hashedToken string, exp time.Duration) (*User, error) {
	var user *User

	err := withTx(s.db, ctx, func(tx *sql.Tx) error {
		var err error
		user, err = s.lockUserByEmail(ctx, tx, email, false)
		if err != nil {
			return err
		}

		query := `SELECT EXISTS (SELECT 1 FROM user_invitations WHERE user_id = $1 AND expiry > $2)`
		if err := s.checkCooldown(ctx, tx, query, user.ID, exp); err != nil {
			return err
		}

		if err := s.deleteUserInvitations(ctx, tx, user.ID); err != nil {
			return err
		}

		return s.createUserInvitation(ctx, tx, hashedToken, exp, user.ID)
	})
	if err != nil {
		return nil, err
	}

	return user, nil
}

// CreatePasswordReset saves a reset token for an active user, replacing any older one.
func (s *UserStore) CreatePasswordReset(ctx context.Context, email, hashedToken string, exp time.Duration) (*User, error) {
	var user *User

	err := withTx(s.db, ctx, func(tx *sql.Tx) error {
		var err error
		user, err = s.lockUserByEmail(ctx, tx, email, true)
		if err != nil {
			return err
		}

		query := `SELECT EXISTS (SELECT 1 FROM password_resets WHERE user_id = $1 AND expiry > $2)`
		if err := s.checkCooldown(ctx, tx, query, user.ID, exp); err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM password_resets WHERE user_id = $1`, user.ID); err != nil {
			return err
		}

		query = `INSERT INTO password_resets (token, user_id, expiry) VALUES ($1, $2, $3)`
		_, err = tx.ExecContext(ctx, query, hashedToken, user.ID, time.Now().Add(exp))
		return err
	})
	if err != nil {
		return nil, err
	}

	return user, nil
}

// ResetPassword uses up the token, saves the new password and logs out every device.
func (s *UserStore) ResetPassword(ctx context.Context, token, newPassword string) error {
	var pw password
	if err := pw.Set(newPassword); err != nil {
		return err
	}

	hash := sha256.Sum256([]byte(token))
	hashedToken := hex.EncodeToString(hash[:])

	return withTx(s.db, ctx, func(tx *sql.Tx) error {
		ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
		defer cancel()

		// Deleting the token as we read it means it only works once
		var userID int64
		query := `DELETE FROM password_resets WHERE token = $1 AND expiry > $2 RETURNING user_id`
		err := tx.QueryRowContext(ctx, query, hashedToken, time.Now()).Scan(&userID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx, `UPDATE users SET password = $1, updated_at = NOW() WHERE id = $2`, pw.hash, userID); err != nil {
			return err
		}

		_, err = tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID)
		return err
	})
}

// lockUserByEmail makes two requests for the same user wait for each other.
func (s *UserStore) lockUserByEmail(ctx context.Context, tx *sql.Tx, email string, active bool) (*User, error) {
	query := `SELECT id, username, email FROM users WHERE email = $1 AND is_active = $2 FOR UPDATE`

	user := &User{}
	err := tx.QueryRowContext(ctx, query, email, active).Scan(&user.ID, &user.Username, &user.Email)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	return user, nil
}

func (s *UserStore) checkCooldown(ctx context.Context, tx *sql.Tx, query string, userID int64, exp time.Duration) error {
	// A token made in the last minute expires later than this
	recent := time.Now().Add(exp - emailCooldown)

	var tooSoon bool
	if err := tx.QueryRowContext(ctx, query, userID, recent).Scan(&tooSoon); err != nil {
		return err
	}
	if tooSoon {
		return ErrTooSoon
	}

	return nil
}
