package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/lib/pq"
)

type LikeStore struct {
	db *sql.DB
}

// Like adds a like. Liking the same post again changes nothing.
func (s *LikeStore) Like(ctx context.Context, postID, userID int64) error {
	query := `INSERT INTO post_likes (post_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	_, err := s.db.ExecContext(ctx, query, postID, userID)

	// 23503: the post was deleted just before we saved the like
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23503" {
		return ErrNotFound
	}

	return err
}

// Unlike removes a like. It is fine if there wasn't one.
func (s *LikeStore) Unlike(ctx context.Context, postID, userID int64) error {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	_, err := s.db.ExecContext(ctx, `DELETE FROM post_likes WHERE post_id = $1 AND user_id = $2`, postID, userID)
	return err
}

// Get returns how many likes a post has, and whether this user is one of them.
func (s *LikeStore) Get(ctx context.Context, postID, userID int64) (count int, likedByMe bool, err error) {
	query := `SELECT COUNT(*), COALESCE(BOOL_OR(user_id = $2), false) FROM post_likes WHERE post_id = $1`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	err = s.db.QueryRowContext(ctx, query, postID, userID).Scan(&count, &likedByMe)
	return count, likedByMe, err
}

// GetUsers returns the people who liked a post, newest like first.
func (s *LikeStore) GetUsers(ctx context.Context, postID, viewerID int64, page Page) ([]Author, error) {
	query := `
		SELECT u.id, u.username, u.first_name, u.last_name, u.profile_image
		FROM post_likes l
		JOIN users u ON u.id = l.user_id
		WHERE l.post_id = $1 AND NOT is_blocked($4, u.id)
		ORDER BY l.created_at DESC, u.id DESC
		LIMIT $2 OFFSET $3
	`

	return queryAuthors(ctx, s.db, query, postID, page.Limit, page.Offset, viewerID)
}
