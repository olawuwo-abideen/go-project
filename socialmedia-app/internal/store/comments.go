package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/lib/pq"
)

type Comment struct {
	ID           int64  `json:"id"`
	PostID       int64  `json:"post_id"`
	ParentID     *int64 `json:"parent_id"` // null, or the comment this one replies to
	UserID       int64  `json:"user_id"`
	Content      string `json:"content"`
	CreatedAt    string `json:"created_at"`
	User         Author `json:"user"`
	LikesCount   int    `json:"likes_count"`
	LikedByMe    bool   `json:"liked_by_me"`
	RepliesCount int    `json:"replies_count"`
}

type CommentStore struct {
	db *sql.DB
}

// selectComments is the start of every query that reads comments.
// $1 is always the logged-in user, for liked_by_me. Removed comments, and
// comments by banned users, are left out.
const selectComments = `
	SELECT c.id, c.post_id, c.parent_id, c.user_id, c.content, c.created_at,
		u.id, u.username, u.first_name, u.last_name, u.profile_image,
		(SELECT COUNT(*) FROM comment_likes l WHERE l.comment_id = c.id) AS likes_count,
		EXISTS (SELECT 1 FROM comment_likes l WHERE l.comment_id = c.id AND l.user_id = $1) AS liked_by_me,
		(SELECT COUNT(*) FROM comments r WHERE r.parent_id = c.id AND r.removed_at IS NULL) AS replies_count
	FROM comments c
	JOIN users u ON u.id = c.user_id AND u.banned_at IS NULL AND c.removed_at IS NULL
`

// GetByPostID returns the comments on a post, newest first. Replies are not
// included: each comment has a replies_count, and GetReplies loads them.
func (s *CommentStore) GetByPostID(ctx context.Context, postID, viewerID int64, page Page) ([]Comment, error) {
	query := selectComments + `
		WHERE c.post_id = $2 AND c.parent_id IS NULL AND NOT is_blocked($1, c.user_id)
		ORDER BY c.created_at DESC, c.id DESC
		LIMIT $3 OFFSET $4
	`

	return s.list(ctx, query, viewerID, postID, page.Limit, page.Offset)
}

// GetReplies returns the replies to a comment, oldest first, so they read like a conversation.
func (s *CommentStore) GetReplies(ctx context.Context, commentID, viewerID int64, page Page) ([]Comment, error) {
	query := selectComments + `
		WHERE c.parent_id = $2 AND NOT is_blocked($1, c.user_id)
		ORDER BY c.created_at, c.id
		LIMIT $3 OFFSET $4
	`

	return s.list(ctx, query, viewerID, commentID, page.Limit, page.Offset)
}

// GetByID only finds the comment if it belongs to that post, and neither
// the viewer nor its author has blocked the other.
func (s *CommentStore) GetByID(ctx context.Context, postID, commentID, viewerID int64) (*Comment, error) {
	comments, err := s.list(ctx, selectComments+`WHERE c.id = $2 AND c.post_id = $3 AND NOT is_blocked($1, c.user_id)`, viewerID, commentID, postID)
	if err != nil {
		return nil, err
	}
	if len(comments) == 0 {
		return nil, ErrNotFound
	}

	return &comments[0], nil
}

// CountByPostID counts every comment on a post, including replies.
func (s *CommentStore) CountByPostID(ctx context.Context, postID int64) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM comments WHERE post_id = $1 AND removed_at IS NULL`, postID).Scan(&count)
	return count, err
}

// Create saves a comment, or a reply when ParentID is set.
func (s *CommentStore) Create(ctx context.Context, comment *Comment) error {
	query := `
		INSERT INTO comments (post_id, user_id, content, parent_id)
		VALUES ($1, $2, $3, $4)
		RETURNING id, created_at
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	err := s.db.QueryRowContext(
		ctx,
		query,
		comment.PostID,
		comment.UserID,
		comment.Content,
		comment.ParentID,
	).Scan(
		&comment.ID,
		&comment.CreatedAt,
	)

	return notFoundIfDeleted(err)
}

// Delete removes a comment. Its replies, likes and reports go too (ON DELETE CASCADE).
func (s *CommentStore) Delete(ctx context.Context, commentID int64) error {
	return s.exec(ctx, `DELETE FROM comments WHERE id = $1`, commentID)
}

// Like adds a like. Liking the same comment again changes nothing.
func (s *CommentStore) Like(ctx context.Context, commentID, userID int64) error {
	return s.exec(ctx, `INSERT INTO comment_likes (comment_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, commentID, userID)
}

func (s *CommentStore) Unlike(ctx context.Context, commentID, userID int64) error {
	return s.exec(ctx, `DELETE FROM comment_likes WHERE comment_id = $1 AND user_id = $2`, commentID, userID)
}

// Report saves a report. Each user can report a comment once.
func (s *CommentStore) Report(ctx context.Context, commentID, userID int64, reason, details string) error {
	query := `INSERT INTO comment_reports (comment_id, user_id, reason, details) VALUES ($1, $2, $3, $4)`

	err := s.exec(ctx, query, commentID, userID, reason, details)

	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" {
		return ErrConflict
	}

	return err
}

func (s *CommentStore) exec(ctx context.Context, query string, args ...any) error {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	_, err := s.db.ExecContext(ctx, query, args...)
	return notFoundIfDeleted(err)
}

func (s *CommentStore) list(ctx context.Context, query string, args ...any) ([]Comment, error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	comments := []Comment{}
	for rows.Next() {
		var c Comment
		err := rows.Scan(
			&c.ID,
			&c.PostID,
			&c.ParentID,
			&c.UserID,
			&c.Content,
			&c.CreatedAt,
			&c.User.ID,
			&c.User.Username,
			&c.User.FirstName,
			&c.User.LastName,
			&c.User.ProfileImage,
			&c.LikesCount,
			&c.LikedByMe,
			&c.RepliesCount,
		)
		if err != nil {
			return nil, err
		}
		comments = append(comments, c)
	}

	return comments, rows.Err()
}

// notFoundIfDeleted handles a post or comment that was deleted just before we saved.
func notFoundIfDeleted(err error) error {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23503" {
		return ErrNotFound
	}

	return err
}
