package store

import (
	"context"

	"github.com/lib/pq"
)

// GetByUserID returns one page of the posts written by a single user.
// viewerID is the logged-in user, so we can say which posts they have liked.
func (s *PostStore) GetByUserID(ctx context.Context, userID, viewerID int64, fq PaginatedFeedQuery) ([]PostWithMetadata, error) {
	// fq.Sort can only be "asc" or "desc", because the handler validates it first
	query := `
		SELECT
			p.id, p.user_id, p.title, p.content, p.created_at, p.updated_at, p.version, COALESCE(p.tags, '{}'),
			u.id, u.username, u.first_name, u.last_name, u.profile_image,
			(SELECT COUNT(*) FROM comments c WHERE c.post_id = p.id AND c.removed_at IS NULL) AS comments_count,
			(SELECT COUNT(*) FROM post_likes l WHERE l.post_id = p.id) AS likes_count,
			EXISTS (SELECT 1 FROM post_likes l WHERE l.post_id = p.id AND l.user_id = $6) AS liked_by_me,
			` + selectPostImages + `
		FROM posts p
		JOIN users u ON u.id = p.user_id
		WHERE p.user_id = $1 AND can_see_posts($6, p.user_id) AND p.removed_at IS NULL AND
			(p.title ILIKE '%' || $4 || '%' OR p.content ILIKE '%' || $4 || '%') AND
			(p.tags @> $5 OR $5 = '{}')
		ORDER BY p.created_at ` + fq.Sort + `, p.id ` + fq.Sort + `
		LIMIT $2 OFFSET $3
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	rows, err := s.db.QueryContext(ctx, query, userID, fq.Limit, fq.Offset, fq.Search, pq.Array(fq.Tags), viewerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	posts := []PostWithMetadata{}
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

		posts = append(posts, p)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return posts, nil
}
