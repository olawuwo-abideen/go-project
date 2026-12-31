package store

import (
	"context"
	"database/sql"
	"errors"
)

// MaxPostImages is how many pictures one post can have.
const MaxPostImages = 4

var ErrTooManyImages = errors.New("a post can have up to 4 images")

type PostImage struct {
	ID  int64   `json:"id"`
	URL FileKey `json:"url"`
}

// PostImages is loaded as one JSON column, so a feed of 20 posts still takes one query.
type PostImages []PostImage

func (p *PostImages) Scan(src any) error {
	return scanJSON(src, (*[]PostImage)(p))
}

// selectPostImages goes in any query where p is the posts table.
const selectPostImages = `(
	SELECT COALESCE(json_agg(json_build_object('id', i.id, 'url', i.image_key) ORDER BY i.id), '[]')
	FROM post_images i WHERE i.post_id = p.id
)`

// AddImage returns ErrTooManyImages if the post is full.
func (s *PostStore) AddImage(ctx context.Context, postID int64, key string) (*PostImage, error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	image := &PostImage{URL: FileKey(key)}
	err := withTx(s.db, ctx, func(tx *sql.Tx) error {
		// Locking the post stops two uploads at once from both taking the last place
		if err := lockPost(ctx, tx, postID); err != nil {
			return err
		}

		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM post_images WHERE post_id = $1`, postID).Scan(&count); err != nil {
			return err
		}
		if count >= MaxPostImages {
			return ErrTooManyImages
		}

		return tx.QueryRowContext(ctx,
			`INSERT INTO post_images (post_id, image_key) VALUES ($1, $2) RETURNING id`, postID, key,
		).Scan(&image.ID)
	})
	if err != nil {
		return nil, err
	}

	return image, nil
}

// DeleteImage returns the key, so the file can be deleted from S3.
func (s *PostStore) DeleteImage(ctx context.Context, postID, imageID int64) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	var key string
	err := s.db.QueryRowContext(ctx,
		`DELETE FROM post_images WHERE id = $1 AND post_id = $2 RETURNING image_key`, imageID, postID,
	).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}

	return key, err
}

func lockPost(ctx context.Context, tx *sql.Tx, postID int64) error {
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM posts WHERE id = $1 AND removed_at IS NULL FOR UPDATE`, postID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}

	return err
}

// queryKeys runs a query that returns file keys.
func queryKeys(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}

	return keys, rows.Err()
}
