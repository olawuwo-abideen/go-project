package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/lib/pq"
)

type Post struct {
	ID         int64      `json:"id"`
	Content    string     `json:"content"`
	Title      string     `json:"title"`
	UserID     int64      `json:"user_id"`
	Tags       []string   `json:"tags"`
	Images     PostImages `json:"images"`
	CreatedAt  string     `json:"created_at"`
	UpdatedAt  string     `json:"updated_at"`
	Version    int        `json:"version"`
	Comments   []Comment  `json:"comments"`
	User       Author     `json:"user"`
	LikesCount int        `json:"likes_count"`
	LikedByMe  bool       `json:"liked_by_me"`
}

// Author is the small, public part of a user that is shown on posts and comments.
type Author struct {
	ID           int64   `json:"id"`
	Username     string  `json:"username"`
	FirstName    string  `json:"firstname"`
	LastName     string  `json:"lastname"`
	ProfileImage FileKey `json:"profile_image_url"`
}

type PostWithMetadata struct {
	Post
	CommentsCount int `json:"comments_count"`
}

type PostStore struct {
	db *sql.DB
}

func (s *PostStore) GetUserFeed(ctx context.Context, userID int64, fq PaginatedFeedQuery) ([]PostWithMetadata, error) {
	query := `
		SELECT 
			p.id, p.user_id, p.title, p.content, p.created_at, p.updated_at, p.version, COALESCE(p.tags, '{}'),
			u.id, u.username, u.first_name, u.last_name, u.profile_image,
			COUNT(c.id) AS comments_count,
			(SELECT COUNT(*) FROM post_likes l WHERE l.post_id = p.id) AS likes_count,
			EXISTS (SELECT 1 FROM post_likes l WHERE l.post_id = p.id AND l.user_id = $1) AS liked_by_me,
			` + selectPostImages + `
		FROM posts p
		LEFT JOIN comments c ON c.post_id = p.id AND c.removed_at IS NULL
		JOIN users u ON u.id = p.user_id
		WHERE (p.user_id = $1 OR p.user_id IN (
			SELECT follower_id FROM followers WHERE user_id = $1
		)) AND
			can_see_posts($1, p.user_id) AND p.removed_at IS NULL AND
			(p.title ILIKE '%' || $4 || '%' OR p.content ILIKE '%' || $4 || '%') AND
			(p.tags @> $5 OR $5 = '{}')
		GROUP BY p.id, u.id
		ORDER BY p.created_at ` + fq.Sort + `
		LIMIT $2 OFFSET $3
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	rows, err := s.db.QueryContext(ctx, query, userID, fq.Limit, fq.Offset, fq.Search, pq.Array(fq.Tags))
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	feed := []PostWithMetadata{}
	for rows.Next() {
		var p PostWithMetadata
		err := rows.Scan(
			&p.ID,
			&p.UserID,
			&p.Title,
			&p.Content,
			&p.CreatedAt,
			&p.UpdatedAt,
			&p.Version,
			pq.Array(&p.Tags),
			&p.User.ID,
			&p.User.Username,
			&p.User.FirstName,
			&p.User.LastName,
			&p.User.ProfileImage,
			&p.CommentsCount,
			&p.LikesCount,
			&p.LikedByMe,
			&p.Images,
		)
		if err != nil {
			return nil, err
		}

		feed = append(feed, p)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return feed, nil
}

func (s *PostStore) Create(ctx context.Context, post *Post) error {
	query := `
		INSERT INTO posts (content, title, user_id, tags)
		VALUES ($1, $2, $3, $4) RETURNING id, created_at, updated_at
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	err := s.db.QueryRowContext(
		ctx,
		query,
		post.Content,
		post.Title,
		post.UserID,
		pq.Array(post.Tags),
	).Scan(
		&post.ID,
		&post.CreatedAt,
		&post.UpdatedAt,
	)
	if err != nil {
		return err
	}

	return nil
}

func (s *PostStore) GetByID(ctx context.Context, id int64) (*Post, error) {
	query := `
		SELECT p.id, p.user_id, p.title, p.content, p.created_at, p.updated_at, COALESCE(p.tags, '{}'), p.version,
			u.id, u.username, u.first_name, u.last_name, u.profile_image,
			` + selectPostImages + `
		FROM posts p
		JOIN users u ON u.id = p.user_id
		WHERE p.id = $1 AND p.removed_at IS NULL
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	var post Post
	err := s.db.QueryRowContext(ctx, query, id).Scan(
		&post.ID,
		&post.UserID,
		&post.Title,
		&post.Content,
		&post.CreatedAt,
		&post.UpdatedAt,
		pq.Array(&post.Tags),
		&post.Version,
		&post.User.ID,
		&post.User.Username,
		&post.User.FirstName,
		&post.User.LastName,
		&post.User.ProfileImage,
		&post.Images,
	)
	if err != nil {
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return nil, ErrNotFound
		default:
			return nil, err
		}
	}

	return &post, nil
}

// Delete returns the keys of the post's images, so the files can be deleted from S3.
func (s *PostStore) Delete(ctx context.Context, postID int64) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	var imageKeys []string
	err := withTx(s.db, ctx, func(tx *sql.Tx) error {
		// Nobody can add an image while we do this
		if err := lockPost(ctx, tx, postID); err != nil {
			return err
		}

		var err error
		imageKeys, err = queryKeys(ctx, tx, `SELECT image_key FROM post_images WHERE post_id = $1`, postID)
		if err != nil {
			return err
		}

		// Its comments, likes and images go too (ON DELETE CASCADE)
		_, err = tx.ExecContext(ctx, `DELETE FROM posts WHERE id = $1`, postID)
		return err
	})

	return imageKeys, err
}

func (s *PostStore) Update(ctx context.Context, post *Post) error {
	query := `
		UPDATE posts
		SET title = $1, content = $2, tags = $3, version = version + 1, updated_at = NOW()
		WHERE id = $4 AND version = $5
		RETURNING version, updated_at
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	err := s.db.QueryRowContext(
		ctx,
		query,
		post.Title,
		post.Content,
		pq.Array(post.Tags),
		post.ID,
		post.Version,
	).Scan(&post.Version, &post.UpdatedAt)
	if err != nil {
		switch {
		case errors.Is(err, sql.ErrNoRows):
			// deleted, or changed by another request since we read it
			return ErrConflict
		default:
			return err
		}
	}

	return nil
}
