package store

import (
	"context"

	"github.com/lib/pq"
)

// selectFeed is the start of every feed query. $1 is always the logged-in user.
// likes.n and comments.n are the counts, so each feed can sort by them.
const selectFeed = `
	SELECT
		p.id, p.user_id, p.title, p.content, p.created_at, p.updated_at, p.version, COALESCE(p.tags, '{}'),
		u.id, u.username, u.first_name, u.last_name, u.profile_image,
		comments.n, likes.n,
		EXISTS (SELECT 1 FROM post_likes l WHERE l.post_id = p.id AND l.user_id = $1),
		` + selectPostImages + `
	FROM posts p
	JOIN users u ON u.id = p.user_id
	CROSS JOIN LATERAL (SELECT COUNT(*) AS n FROM comments c WHERE c.post_id = p.id AND c.removed_at IS NULL) comments
	CROSS JOIN LATERAL (SELECT COUNT(*) AS n FROM post_likes l WHERE l.post_id = p.id) likes
`

// GetLatestFeed returns everyone's posts, newest first.
func (s *PostStore) GetLatestFeed(ctx context.Context, viewerID int64, page Page) ([]PostWithMetadata, error) {
	query := selectFeed + `
		WHERE can_see_posts($1, p.user_id) AND p.removed_at IS NULL
		ORDER BY p.created_at DESC, p.id DESC
		LIMIT $2 OFFSET $3
	`

	return s.listFeed(ctx, query, viewerID, page)
}

// GetTrendingFeed returns posts from the last 7 days that are getting the most attention.
//
// The score is (likes + 2 x comments), divided by the post's age. A comment takes
// more effort than a like, so it counts double. Dividing by age lets new posts
// overtake old ones, so the same post can't stay at the top all week.
func (s *PostStore) GetTrendingFeed(ctx context.Context, viewerID int64, page Page) ([]PostWithMetadata, error) {
	query := selectFeed + `
		WHERE p.created_at > NOW() - INTERVAL '7 days' AND can_see_posts($1, p.user_id) AND p.removed_at IS NULL
		ORDER BY
			(likes.n + 2 * comments.n)
				/ POWER(GREATEST(EXTRACT(EPOCH FROM NOW() - p.created_at), 0)::float / 3600 + 2, 1.5) DESC,
			p.created_at DESC, p.id DESC
		LIMIT $2 OFFSET $3
	`

	return s.listFeed(ctx, query, viewerID, page)
}

// GetPersonalisedFeed puts the posts this user is most likely to enjoy first.
//
// A post scores 5 if they follow the author, 2 for each tag it shares with posts
// they have liked (up to 3 tags), and a little for being popular. The score fades
// as the post gets older. Their own posts are left out.
func (s *PostStore) GetPersonalisedFeed(ctx context.Context, viewerID int64, page Page) ([]PostWithMetadata, error) {
	query := `
		WITH liked_tags AS (
			SELECT DISTINCT UNNEST(lp.tags) AS tag
			FROM post_likes pl
			JOIN posts lp ON lp.id = pl.post_id
			WHERE pl.user_id = $1
		)
	` + selectFeed + `
		CROSS JOIN LATERAL (
			SELECT COUNT(*) AS n FROM liked_tags WHERE liked_tags.tag = ANY (p.tags)
		) matching
		WHERE p.user_id <> $1 AND can_see_posts($1, p.user_id) AND p.removed_at IS NULL
		ORDER BY
			(
				1
				+ CASE WHEN EXISTS (
					SELECT 1 FROM followers f WHERE f.user_id = $1 AND f.follower_id = p.user_id
				) THEN 5 ELSE 0 END
				+ 2 * LEAST(matching.n, 3)
				+ LN(1 + likes.n + 2 * comments.n)
			) / (GREATEST(EXTRACT(EPOCH FROM NOW() - p.created_at), 0)::float / 86400 + 1) DESC,
			p.created_at DESC, p.id DESC
		LIMIT $2 OFFSET $3
	`

	return s.listFeed(ctx, query, viewerID, page)
}

func (s *PostStore) listFeed(ctx context.Context, query string, viewerID int64, page Page) ([]PostWithMetadata, error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	rows, err := s.db.QueryContext(ctx, query, viewerID, page.Limit, page.Offset)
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

	return feed, rows.Err()
}
