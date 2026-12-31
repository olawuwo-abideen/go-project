package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/lib/pq"
)

type AdminUser struct {
	ID               int64   `json:"id"`
	UUID             string  `json:"uuid"`
	Username         string  `json:"username"`
	Email            string  `json:"email"`
	FirstName        string  `json:"firstname"`
	LastName         string  `json:"lastname"`
	Bio              string  `json:"bio"`
	ProfileImage     FileKey `json:"profile_image_url"`
	Role             string  `json:"role"`
	Status           string  `json:"status"` // active, unverified, suspended or banned
	SuspendedUntil   *string `json:"suspended_until"`
	BannedAt         *string `json:"banned_at"`
	ModerationReason string  `json:"moderation_reason"`
	IsPrivate        bool    `json:"is_private"`
	TwoFactorEnabled bool    `json:"two_factor_enabled"`
	CreatedAt        string  `json:"created_at"`
}

// AdminUserDetails adds the numbers that help decide what to do about someone.
type AdminUserDetails struct {
	AdminUser
	PostsCount           int `json:"posts_count"`
	CommentsCount        int `json:"comments_count"`
	FollowersCount       int `json:"followers_count"`
	FollowingCount       int `json:"following_count"`
	ReportsAgainstCount  int `json:"reports_against_count"`
	RemovedPostsCount    int `json:"removed_posts_count"`
	RemovedCommentsCount int `json:"removed_comments_count"`
}

// UserFilter narrows the list. An empty field means everything.
type UserFilter struct {
	Search string
	Status string
}

// AdminUserUpdate holds the new values. A nil field is left as it is.
type AdminUserUpdate struct {
	Username  *string
	FirstName *string
	LastName  *string
	Bio       *string
	Role      *string
	Activate  bool // lift a suspension or a ban
}

// AccountStatus says whether a user is allowed to log in.
type AccountStatus struct {
	Banned         bool
	SuspendedUntil *time.Time // nil when not suspended
}

const selectAdminUsers = `
	SELECT * FROM (
		SELECT u.id, u.uuid, u.username, u.email, u.first_name, u.last_name, u.bio, u.profile_image, r.name AS role,
			CASE
				WHEN u.banned_at IS NOT NULL THEN 'banned'
				WHEN u.suspended_until > NOW() THEN 'suspended'
				WHEN NOT u.is_active THEN 'unverified'
				ELSE 'active'
			END AS status,
			u.suspended_until, u.banned_at, u.moderation_reason, u.is_private, u.two_factor_enabled, u.created_at
		FROM users u
		JOIN roles r ON r.id = u.role_id
	) u
`

// GetUsers returns the newest accounts first.
func (s *AdminStore) GetUsers(ctx context.Context, filter UserFilter, page Page) ([]AdminUser, error) {
	query := selectAdminUsers + `
		WHERE ($1::text = '' OR u.status = $1)
			AND ($2::text = '' OR u.username ILIKE '%' || $2 || '%' OR u.email::text ILIKE '%' || $2 || '%'
				OR u.first_name || ' ' || u.last_name ILIKE '%' || $2 || '%')
		ORDER BY u.id DESC
		LIMIT $3 OFFSET $4
	`

	return queryList(ctx, s.db, scanAdminUser, query, filter.Status, filter.Search, page.Limit, page.Offset)
}

func (s *AdminStore) GetUser(ctx context.Context, userID int64) (*AdminUserDetails, error) {
	users, err := queryList(ctx, s.db, scanAdminUser, selectAdminUsers+`WHERE u.id = $1`, userID)
	if err != nil {
		return nil, err
	}
	if len(users) == 0 {
		return nil, ErrNotFound
	}

	query := `
		SELECT
			(SELECT COUNT(*) FROM posts WHERE user_id = $1),
			(SELECT COUNT(*) FROM comments WHERE user_id = $1),
			(SELECT COUNT(*) FROM followers WHERE follower_id = $1),
			(SELECT COUNT(*) FROM followers WHERE user_id = $1),
			(SELECT COUNT(*) FROM user_reports WHERE reported_user_id = $1)
				+ (SELECT COUNT(*) FROM comment_reports cr JOIN comments c ON c.id = cr.comment_id WHERE c.user_id = $1),
			(SELECT COUNT(*) FROM posts WHERE user_id = $1 AND removed_at IS NOT NULL),
			(SELECT COUNT(*) FROM comments WHERE user_id = $1 AND removed_at IS NOT NULL)
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	d := &AdminUserDetails{AdminUser: users[0]}
	err = s.db.QueryRowContext(ctx, query, userID).Scan(
		&d.PostsCount,
		&d.CommentsCount,
		&d.FollowersCount,
		&d.FollowingCount,
		&d.ReportsAgainstCount,
		&d.RemovedPostsCount,
		&d.RemovedCommentsCount,
	)

	return d, err
}

func (s *AdminStore) UpdateUser(ctx context.Context, userID int64, u AdminUserUpdate, entry AuditEntry) error {
	query := `
		UPDATE users
		SET username = COALESCE($2, username),
			first_name = COALESCE($3, first_name),
			last_name = COALESCE($4, last_name),
			bio = COALESCE($5, bio),
			role_id = COALESCE((SELECT id FROM roles WHERE name = $6), role_id),
			suspended_until = CASE WHEN $7 THEN NULL ELSE suspended_until END,
			banned_at = CASE WHEN $7 THEN NULL ELSE banned_at END,
			moderation_reason = CASE WHEN $7 THEN '' ELSE moderation_reason END,
			updated_at = NOW()
		WHERE id = $1
	`

	err := s.change(ctx, entry, func(ctx context.Context, tx *sql.Tx) error {
		return oneRow(tx.ExecContext(ctx, query, userID, u.Username, u.FirstName, u.LastName, u.Bio, u.Role, u.Activate))
	})

	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" {
		return ErrDuplicateUsername
	}

	return err
}

// SuspendUser stops someone logging in until a date. It returns ErrConflict if they are banned.
func (s *AdminStore) SuspendUser(ctx context.Context, userID int64, until time.Time, reason string, entry AuditEntry) error {
	query := `UPDATE users SET suspended_until = $2, moderation_reason = $3 WHERE id = $1 AND banned_at IS NULL`

	return s.stopUser(ctx, userID, entry, query, until, reason)
}

// BanUser stops someone logging in for good, and hides their profile, posts and comments.
// It returns ErrConflict if they are already banned.
func (s *AdminStore) BanUser(ctx context.Context, userID int64, reason string, entry AuditEntry) error {
	query := `
		UPDATE users SET banned_at = NOW(), suspended_until = NULL, moderation_reason = $2
		WHERE id = $1 AND banned_at IS NULL
	`

	return s.stopUser(ctx, userID, entry, query, reason)
}

// stopUser runs the query, then logs the user out of every device.
func (s *AdminStore) stopUser(ctx context.Context, userID int64, entry AuditEntry, query string, args ...any) error {
	return s.change(ctx, entry, func(ctx context.Context, tx *sql.Tx) error {
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}

		err = oneRow(tx.ExecContext(ctx, query, append([]any{userID}, args...)...))
		if errors.Is(err, ErrNotFound) {
			return ErrConflict // the user exists, so they must already be banned
		}
		if err != nil {
			return err
		}

		_, err = tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID)
		return err
	})
}

// GetAccountStatus is checked each time someone logs in.
func (s *AdminStore) GetAccountStatus(ctx context.Context, userID int64) (AccountStatus, error) {
	query := `
		SELECT banned_at IS NOT NULL, CASE WHEN suspended_until > NOW() THEN suspended_until END
		FROM users WHERE id = $1
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	var status AccountStatus
	err := s.db.QueryRowContext(ctx, query, userID).Scan(&status.Banned, &status.SuspendedUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return status, ErrNotFound
	}

	return status, err
}

func scanAdminUser(rows *sql.Rows, u *AdminUser) error {
	return rows.Scan(
		&u.ID, &u.UUID, &u.Username, &u.Email, &u.FirstName, &u.LastName, &u.Bio, &u.ProfileImage, &u.Role, &u.Status,
		&u.SuspendedUntil, &u.BannedAt, &u.ModerationReason, &u.IsPrivate, &u.TwoFactorEnabled, &u.CreatedAt,
	)
}
