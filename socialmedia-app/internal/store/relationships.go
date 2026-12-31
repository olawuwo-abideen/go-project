package store

import (
	"context"
	"database/sql"
	"errors"
)

const (
	FollowStatusNone      = "none"
	FollowStatusRequested = "requested"
	FollowStatusFollowing = "following"
)

// Relationship is how the logged-in user stands with another user.
type Relationship struct {
	Blocked      bool // either one has blocked the other
	IsPrivate    bool
	CanSeePosts  bool
	FollowStatus string
}

// RelationshipStore handles blocking, private accounts and follow requests.
type RelationshipStore struct {
	db *sql.DB
}

// Get returns ErrNotFound if the other user doesn't exist.
func (s *RelationshipStore) Get(ctx context.Context, viewerID, userID int64) (Relationship, error) {
	query := `
		SELECT is_blocked($1, u.id), u.is_private, can_see_posts($1, u.id),
			CASE
				WHEN EXISTS (SELECT 1 FROM followers WHERE user_id = $1 AND follower_id = u.id) THEN 'following'
				WHEN EXISTS (SELECT 1 FROM follow_requests WHERE requester_id = $1 AND target_id = u.id) THEN 'requested'
				ELSE 'none'
			END
		FROM users u
		WHERE u.id = $2 AND u.is_active = true AND u.banned_at IS NULL
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	var rel Relationship
	err := s.db.QueryRowContext(ctx, query, viewerID, userID).Scan(
		&rel.Blocked,
		&rel.IsPrivate,
		&rel.CanSeePosts,
		&rel.FollowStatus,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return rel, ErrNotFound
	}

	return rel, err
}

// Block also removes any follows and follow requests between the two people.
func (s *RelationshipStore) Block(ctx context.Context, blockerID, blockedID int64) error {
	return s.inOrder(ctx, []any{blockerID, blockedID},
		`INSERT INTO user_blocks (blocker_id, blocked_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		`DELETE FROM followers WHERE (user_id = $1 AND follower_id = $2) OR (user_id = $2 AND follower_id = $1)`,
		`DELETE FROM follow_requests WHERE (requester_id = $1 AND target_id = $2) OR (requester_id = $2 AND target_id = $1)`,
	)
}

// Unblock does not bring back the old follows.
func (s *RelationshipStore) Unblock(ctx context.Context, blockerID, blockedID int64) error {
	return s.inOrder(ctx, []any{blockerID, blockedID},
		`DELETE FROM user_blocks WHERE blocker_id = $1 AND blocked_id = $2`,
	)
}

// GetBlocked returns the people this user has blocked, newest first.
func (s *RelationshipStore) GetBlocked(ctx context.Context, userID int64, page Page) ([]Author, error) {
	query := `
		SELECT u.id, u.username, u.first_name, u.last_name, u.profile_image
		FROM user_blocks b
		JOIN users u ON u.id = b.blocked_id
		WHERE b.blocker_id = $1
		ORDER BY b.created_at DESC, u.id DESC
		LIMIT $2 OFFSET $3
	`

	return queryAuthors(ctx, s.db, query, userID, page.Limit, page.Offset)
}

// SetPrivate changes who can see the account. Going public accepts everyone
// who was waiting, because they no longer need permission.
func (s *RelationshipStore) SetPrivate(ctx context.Context, userID int64, private bool) error {
	if private {
		return s.inOrder(ctx, []any{userID},
			`UPDATE users SET is_private = true, updated_at = NOW() WHERE id = $1`,
		)
	}

	return s.inOrder(ctx, []any{userID},
		`UPDATE users SET is_private = false, updated_at = NOW() WHERE id = $1`,
		`INSERT INTO followers (user_id, follower_id)
			SELECT requester_id, target_id FROM follow_requests WHERE target_id = $1
			ON CONFLICT DO NOTHING`,
		`DELETE FROM follow_requests WHERE target_id = $1`,
	)
}

// RequestFollow asks to follow a private account. Asking twice changes nothing.
func (s *RelationshipStore) RequestFollow(ctx context.Context, requesterID, targetID int64) error {
	return s.inOrder(ctx, []any{requesterID, targetID},
		`INSERT INTO follow_requests (requester_id, target_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
	)
}

// GetFollowRequests returns the people waiting to follow this user, oldest first.
func (s *RelationshipStore) GetFollowRequests(ctx context.Context, userID int64, page Page) ([]Author, error) {
	query := `
		SELECT u.id, u.username, u.first_name, u.last_name, u.profile_image
		FROM follow_requests fr
		JOIN users u ON u.id = fr.requester_id
		WHERE fr.target_id = $1
		ORDER BY fr.created_at, u.id
		LIMIT $2 OFFSET $3
	`

	return queryAuthors(ctx, s.db, query, userID, page.Limit, page.Offset)
}

// AcceptFollowRequest returns ErrNotFound if that person hasn't asked.
func (s *RelationshipStore) AcceptFollowRequest(ctx context.Context, userID, requesterID int64) error {
	return withTx(s.db, ctx, func(tx *sql.Tx) error {
		if err := deleteFollowRequest(ctx, tx, requesterID, userID); err != nil {
			return err
		}

		_, err := tx.ExecContext(ctx,
			`INSERT INTO followers (user_id, follower_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			requesterID, userID,
		)
		return err
	})
}

// DeleteFollowRequest is used to decline a request, or to cancel your own.
func (s *RelationshipStore) DeleteFollowRequest(ctx context.Context, requesterID, targetID int64) error {
	return withTx(s.db, ctx, func(tx *sql.Tx) error {
		return deleteFollowRequest(ctx, tx, requesterID, targetID)
	})
}

func deleteFollowRequest(ctx context.Context, tx *sql.Tx, requesterID, targetID int64) error {
	res, err := tx.ExecContext(ctx,
		`DELETE FROM follow_requests WHERE requester_id = $1 AND target_id = $2`,
		requesterID, targetID,
	)
	if err != nil {
		return err
	}

	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrNotFound
	}

	return nil
}

// inOrder runs the queries together: either all of them work or none of them do.
func (s *RelationshipStore) inOrder(ctx context.Context, args []any, queries ...string) error {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	return withTx(s.db, ctx, func(tx *sql.Tx) error {
		for _, query := range queries {
			if _, err := tx.ExecContext(ctx, query, args...); err != nil {
				return notFoundIfDeleted(err)
			}
		}
		return nil
	})
}
