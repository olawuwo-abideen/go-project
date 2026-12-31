package store

import (
	"context"
	"database/sql"
	"time"
)

// DashboardStats is the totals at the top of an admin dashboard.
type DashboardStats struct {
	TotalUsers      int `json:"total_users"`
	NewUsersToday   int `json:"new_users_today"`
	NewUsers7Days   int `json:"new_users_7_days"`
	UnverifiedUsers int `json:"unverified_users"`
	SuspendedUsers  int `json:"suspended_users"`
	BannedUsers     int `json:"banned_users"`
	TotalPosts      int `json:"total_posts"`
	RemovedPosts    int `json:"removed_posts"`
	TotalComments   int `json:"total_comments"`
	RemovedComments int `json:"removed_comments"`
	TotalLikes      int `json:"total_likes"`
	PendingReports  int `json:"pending_reports"`
}

// DailyMetrics is what happened on one day (UTC).
type DailyMetrics struct {
	Date     string `json:"date"`
	Signups  int    `json:"signups"`
	Posts    int    `json:"posts"`
	Comments int    `json:"comments"`
	Likes    int    `json:"likes"`
	Reports  int    `json:"reports"`
}

func (s *AdminStore) GetStats(ctx context.Context) (*DashboardStats, error) {
	query := `
		SELECT
			(SELECT COUNT(*) FROM users),
			(SELECT COUNT(*) FROM users WHERE created_at >= DATE_TRUNC('day', NOW() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'),
			(SELECT COUNT(*) FROM users WHERE created_at > NOW() - INTERVAL '7 days'),
			(SELECT COUNT(*) FROM users WHERE NOT is_active),
			(SELECT COUNT(*) FROM users WHERE suspended_until > NOW() AND banned_at IS NULL),
			(SELECT COUNT(*) FROM users WHERE banned_at IS NOT NULL),
			(SELECT COUNT(*) FROM posts),
			(SELECT COUNT(*) FROM posts WHERE removed_at IS NOT NULL),
			(SELECT COUNT(*) FROM comments),
			(SELECT COUNT(*) FROM comments WHERE removed_at IS NOT NULL),
			(SELECT COUNT(*) FROM post_likes) + (SELECT COUNT(*) FROM comment_likes),
			(SELECT COUNT(*) FROM user_reports WHERE status = 'pending')
				+ (SELECT COUNT(*) FROM comment_reports WHERE status = 'pending')
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	st := &DashboardStats{}
	err := s.db.QueryRowContext(ctx, query).Scan(
		&st.TotalUsers, &st.NewUsersToday, &st.NewUsers7Days, &st.UnverifiedUsers, &st.SuspendedUsers, &st.BannedUsers,
		&st.TotalPosts, &st.RemovedPosts, &st.TotalComments, &st.RemovedComments, &st.TotalLikes, &st.PendingReports,
	)
	return st, err
}

// GetMetrics returns one row for each of the last few days, oldest first, ready for a chart.
func (s *AdminStore) GetMetrics(ctx context.Context, days int) ([]DailyMetrics, error) {
	query := `
		WITH events AS (
			SELECT created_at, 'signup' AS kind FROM users
			UNION ALL SELECT created_at, 'post' FROM posts
			UNION ALL SELECT created_at, 'comment' FROM comments
			UNION ALL SELECT created_at, 'like' FROM post_likes
			UNION ALL SELECT created_at, 'like' FROM comment_likes
			UNION ALL SELECT created_at, 'report' FROM user_reports
			UNION ALL SELECT created_at, 'report' FROM comment_reports
		), today AS (
			SELECT (NOW() AT TIME ZONE 'UTC')::date AS date
		), days AS (
			SELECT today.date - n AS date FROM today, GENERATE_SERIES(0, $1::int - 1) n
		)
		SELECT TO_CHAR(d.date, 'YYYY-MM-DD'),
			COUNT(*) FILTER (WHERE e.kind = 'signup'),
			COUNT(*) FILTER (WHERE e.kind = 'post'),
			COUNT(*) FILTER (WHERE e.kind = 'comment'),
			COUNT(*) FILTER (WHERE e.kind = 'like'),
			COUNT(*) FILTER (WHERE e.kind = 'report')
		FROM days d
		LEFT JOIN events e ON (e.created_at AT TIME ZONE 'UTC')::date = d.date
		GROUP BY d.date
		ORDER BY d.date
	`

	return queryList(ctx, s.db, func(rows *sql.Rows, m *DailyMetrics) error {
		return rows.Scan(&m.Date, &m.Signups, &m.Posts, &m.Comments, &m.Likes, &m.Reports)
	}, query, days)
}

// Ping checks the database answers, and how long it takes.
func (s *AdminStore) Ping(ctx context.Context) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	start := time.Now()
	err := s.db.PingContext(ctx)
	return time.Since(start), err
}
