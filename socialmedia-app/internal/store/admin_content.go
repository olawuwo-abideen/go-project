package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/lib/pq"
)

type AdminPost struct {
	ID            int64      `json:"id"`
	Title         string     `json:"title"`
	Content       string     `json:"content"`
	Tags          []string   `json:"tags"`
	Images        PostImages `json:"images"`
	User          Author     `json:"user"`
	LikesCount    int        `json:"likes_count"`
	CommentsCount int        `json:"comments_count"`
	RemovedAt     *string    `json:"removed_at"`
	RemovedReason string     `json:"removed_reason"`
	CreatedAt     string     `json:"created_at"`
}

type AdminComment struct {
	ID            int64   `json:"id"`
	PostID        int64   `json:"post_id"`
	ParentID      *int64  `json:"parent_id"`
	Content       string  `json:"content"`
	User          Author  `json:"user"`
	LikesCount    int     `json:"likes_count"`
	ReportsCount  int     `json:"reports_count"`
	RemovedAt     *string `json:"removed_at"`
	RemovedReason string  `json:"removed_reason"`
	CreatedAt     string  `json:"created_at"`
}

// ContentFilter narrows the list. An empty field, or a UserID of 0, means everything.
type ContentFilter struct {
	Search string
	Status string // visible or removed
	UserID int64
}

// GetPosts returns every post, including private and removed ones, newest first.
func (s *AdminStore) GetPosts(ctx context.Context, filter ContentFilter, page Page) ([]AdminPost, error) {
	query := `
		SELECT p.id, p.title, p.content, COALESCE(p.tags, '{}'), u.id, u.username, u.first_name, u.last_name, u.profile_image,
			(SELECT COUNT(*) FROM post_likes l WHERE l.post_id = p.id),
			(SELECT COUNT(*) FROM comments c WHERE c.post_id = p.id),
			p.removed_at, p.removed_reason, p.created_at, ` + selectPostImages + `
		FROM posts p
		JOIN users u ON u.id = p.user_id
		WHERE ($1::text = '' OR p.title ILIKE '%' || $1 || '%' OR p.content ILIKE '%' || $1 || '%')
			AND ($2::text = '' OR ($2 = 'removed') = (p.removed_at IS NOT NULL))
			AND ($3::bigint = 0 OR p.user_id = $3)
		ORDER BY p.id DESC
		LIMIT $4 OFFSET $5
	`

	return queryList(ctx, s.db, func(rows *sql.Rows, p *AdminPost) error {
		return rows.Scan(
			&p.ID, &p.Title, &p.Content, pq.Array(&p.Tags), &p.User.ID, &p.User.Username, &p.User.FirstName, &p.User.LastName, &p.User.ProfileImage,
			&p.LikesCount, &p.CommentsCount, &p.RemovedAt, &p.RemovedReason, &p.CreatedAt, &p.Images,
		)
	}, query, filter.Search, filter.Status, filter.UserID, page.Limit, page.Offset)
}

// GetComments returns every comment and reply, including removed ones, newest first.
func (s *AdminStore) GetComments(ctx context.Context, filter ContentFilter, page Page) ([]AdminComment, error) {
	query := `
		SELECT c.id, c.post_id, c.parent_id, c.content, u.id, u.username, u.first_name, u.last_name, u.profile_image,
			(SELECT COUNT(*) FROM comment_likes l WHERE l.comment_id = c.id),
			(SELECT COUNT(*) FROM comment_reports r WHERE r.comment_id = c.id),
			c.removed_at, c.removed_reason, c.created_at
		FROM comments c
		JOIN users u ON u.id = c.user_id
		WHERE ($1::text = '' OR c.content ILIKE '%' || $1 || '%')
			AND ($2::text = '' OR ($2 = 'removed') = (c.removed_at IS NOT NULL))
			AND ($3::bigint = 0 OR c.user_id = $3)
		ORDER BY c.id DESC
		LIMIT $4 OFFSET $5
	`

	return queryList(ctx, s.db, func(rows *sql.Rows, c *AdminComment) error {
		return rows.Scan(
			&c.ID, &c.PostID, &c.ParentID, &c.Content, &c.User.ID, &c.User.Username, &c.User.FirstName, &c.User.LastName, &c.User.ProfileImage,
			&c.LikesCount, &c.ReportsCount, &c.RemovedAt, &c.RemovedReason, &c.CreatedAt,
		)
	}, query, filter.Search, filter.Status, filter.UserID, page.Limit, page.Offset)
}

// RemovePost hides a post from everyone, including its author.
// It returns ErrConflict if it was already removed.
func (s *AdminStore) RemovePost(ctx context.Context, postID int64, reason string, entry AuditEntry) error {
	return s.change(ctx, entry, func(ctx context.Context, tx *sql.Tx) error {
		return remove(ctx, tx,
			`SELECT removed_at IS NOT NULL FROM posts WHERE id = $1 FOR UPDATE`,
			`UPDATE posts SET removed_at = NOW(), removed_reason = $2 WHERE id = $1`,
			postID, reason,
		)
	})
}

// RemoveComment hides a comment, and resolves the open reports about it.
// It returns ErrConflict if it was already removed.
func (s *AdminStore) RemoveComment(ctx context.Context, commentID int64, reason string, entry AuditEntry) error {
	return s.change(ctx, entry, func(ctx context.Context, tx *sql.Tx) error {
		err := remove(ctx, tx,
			`SELECT removed_at IS NOT NULL FROM comments WHERE id = $1 FOR UPDATE`,
			`UPDATE comments SET removed_at = NOW(), removed_reason = $2 WHERE id = $1`,
			commentID, reason,
		)
		if err != nil {
			return err
		}

		_, err = tx.ExecContext(ctx,
			`UPDATE comment_reports SET status = 'resolved' WHERE comment_id = $1 AND status IN ('pending', 'reviewing')`,
			commentID,
		)
		return err
	})
}

func remove(ctx context.Context, tx *sql.Tx, checkQuery, removeQuery string, id int64, reason string) error {
	var alreadyRemoved bool
	err := tx.QueryRowContext(ctx, checkQuery, id).Scan(&alreadyRemoved)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if alreadyRemoved {
		return ErrConflict
	}

	_, err = tx.ExecContext(ctx, removeQuery, id, reason)
	return err
}
