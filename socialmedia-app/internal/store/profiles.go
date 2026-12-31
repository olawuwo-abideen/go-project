package store

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"time"

	"github.com/lib/pq"
)

var ErrInvalidCode = errors.New("invalid or expired code")

const maxCodeAttempts = 5

// Profile is what a user can see about their own account.
type Profile struct {
	ID               int64
	UUID             string
	Username         string
	Email            string
	FirstName        string
	LastName         string
	Bio              string
	DOB              string
	ProfileImage     string
	TwoFactorEnabled bool
	IsPrivate        bool
	CreatedAt        string
	UpdatedAt        string
}

// ProfileUpdate holds the new values. A nil field is left as it is.
type ProfileUpdate struct {
	Username  *string
	FirstName *string
	LastName  *string
	Bio       *string
	DOB       *string
}

type ProfileStore struct {
	db *sql.DB
}

func (s *ProfileStore) Get(ctx context.Context, userID int64) (*Profile, error) {
	query := `
		SELECT id, uuid, username, email, first_name, last_name, bio, COALESCE(dob::text, ''),
			profile_image, two_factor_enabled, is_private, created_at, updated_at
		FROM users
		WHERE id = $1 AND is_active = true
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	p := &Profile{}
	err := s.db.QueryRowContext(ctx, query, userID).Scan(
		&p.ID,
		&p.UUID,
		&p.Username,
		&p.Email,
		&p.FirstName,
		&p.LastName,
		&p.Bio,
		&p.DOB,
		&p.ProfileImage,
		&p.TwoFactorEnabled,
		&p.IsPrivate,
		&p.CreatedAt,
		&p.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	return p, nil
}

func (s *ProfileStore) Update(ctx context.Context, userID int64, u ProfileUpdate) error {
	// COALESCE keeps the old value when the new one is NULL
	query := `
		UPDATE users
		SET username = COALESCE($2, username),
			first_name = COALESCE($3, first_name),
			last_name = COALESCE($4, last_name),
			bio = COALESCE($5, bio),
			dob = COALESCE($6::date, dob),
			updated_at = NOW()
		WHERE id = $1
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	_, err := s.db.ExecContext(ctx, query, userID, u.Username, u.FirstName, u.LastName, u.Bio, u.DOB)

	// username is the only unique column changed here
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" {
		return ErrDuplicateUsername
	}

	return err
}

// SetImage saves the new image key and returns the old one, so it can be deleted.
func (s *ProfileStore) SetImage(ctx context.Context, userID int64, key string) (string, error) {
	query := `
		UPDATE users u
		SET profile_image = $2, updated_at = NOW()
		FROM (SELECT id, profile_image FROM users WHERE id = $1 FOR UPDATE) old
		WHERE u.id = old.id
		RETURNING old.profile_image
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	var oldKey string
	err := s.db.QueryRowContext(ctx, query, userID, key).Scan(&oldKey)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}

	return oldKey, err
}

// SaveDeletionCode stores the hashed code. It returns ErrTooSoon if one was made in the last minute.
func (s *ProfileStore) SaveDeletionCode(ctx context.Context, userID int64, code string, exp time.Duration) error {
	query := `
		INSERT INTO account_deletion_codes (user_id, code_hash, attempts, created_at, expiry)
		VALUES ($1, $2, 0, $3, $4)
		ON CONFLICT (user_id) DO UPDATE
		SET code_hash = EXCLUDED.code_hash, attempts = 0, created_at = EXCLUDED.created_at, expiry = EXCLUDED.expiry
		WHERE account_deletion_codes.created_at <= $5
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	now := time.Now()
	hash := sha256.Sum256([]byte(code))

	res, err := s.db.ExecContext(ctx, query, userID, hash[:], now, now.Add(exp), now.Add(-emailCooldown))
	if err != nil {
		return err
	}

	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrTooSoon
	}

	return nil
}

// CancelDeletionCode removes the code, for example when the email couldn't be sent.
func (s *ProfileStore) CancelDeletionCode(ctx context.Context, userID int64) error {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	_, err := s.db.ExecContext(ctx, `DELETE FROM account_deletion_codes WHERE user_id = $1`, userID)
	return err
}

// DeleteAccount checks the code and deletes everything the user owns. It returns the keys
// of all their files, so those can be deleted from S3.
func (s *ProfileStore) DeleteAccount(ctx context.Context, userID int64, code string) ([]string, error) {
	if err := s.checkDeletionCode(ctx, userID, code); err != nil {
		return nil, err
	}

	var fileKeys []string
	err := withTx(s.db, ctx, func(tx *sql.Tx) error {
		ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
		defer cancel()

		// Followers, messages, sessions, reset tokens and codes go with the user (ON DELETE CASCADE)
		queries := []string{
			`DELETE FROM post_images WHERE post_id IN (SELECT id FROM posts WHERE user_id = $1) RETURNING image_key`,
			`DELETE FROM messages WHERE sender_id = $1 AND attachment IS NOT NULL RETURNING attachment->>'key'`,
			`DELETE FROM comments WHERE user_id = $1 OR post_id IN (SELECT id FROM posts WHERE user_id = $1)`,
			`DELETE FROM posts WHERE user_id = $1`,
			`DELETE FROM user_invitations WHERE user_id = $1`,
			`DELETE FROM users WHERE id = $1 RETURNING profile_image`,
		}
		for _, query := range queries {
			keys, err := queryKeys(ctx, tx, query, userID)
			if err != nil {
				return err
			}
			fileKeys = append(fileKeys, keys...)
		}

		return nil
	})

	return fileKeys, err
}

func (s *ProfileStore) checkDeletionCode(ctx context.Context, userID int64, code string) error {
	// Count the attempt before checking, so guesses can't be sent all at once
	query := `
		UPDATE account_deletion_codes
		SET attempts = attempts + 1
		WHERE user_id = $1 AND expiry > $2 AND attempts < $3
		RETURNING code_hash
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	var savedHash []byte
	err := s.db.QueryRowContext(ctx, query, userID, time.Now(), maxCodeAttempts).Scan(&savedHash)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvalidCode
	}
	if err != nil {
		return err
	}

	hash := sha256.Sum256([]byte(code))
	if subtle.ConstantTimeCompare(hash[:], savedHash) != 1 {
		return ErrInvalidCode
	}

	return nil
}
