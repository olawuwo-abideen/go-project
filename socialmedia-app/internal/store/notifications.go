package store

import (
	"context"
	"database/sql"
	"errors"
)

const (
	NotificationPostLike       = "post_like"
	NotificationCommentLike    = "comment_like"
	NotificationComment        = "comment"
	NotificationReply          = "reply"
	NotificationFollow         = "follow"
	NotificationFollowRequest  = "follow_request"
	NotificationFollowAccepted = "follow_accepted"
)

type Notification struct {
	ID        int64  `json:"id"`
	Type      string `json:"type" example:"post_like"`
	Message   string `json:"message" example:"mary liked your post"`
	Actor     Author `json:"actor"` // who did it
	PostID    *int64 `json:"post_id"`
	CommentID *int64 `json:"comment_id"`
	Preview   string `json:"preview"` // the start of the comment, or the post's title
	IsRead    bool   `json:"is_read"`
	CreatedAt string `json:"created_at"`
}

// NewNotification describes something that just happened.
type NewNotification struct {
	UserID    int64 // who should hear about it
	ActorID   int64 // who did it
	Type      string
	PostID    *int64
	CommentID *int64
}

type NotificationPreferences struct {
	Likes    bool `json:"likes"`
	Comments bool `json:"comments"` // comments and replies
	Follows  bool `json:"follows"`  // new followers, and follow requests
}

// NotificationPreferencesUpdate holds the new values. A nil field is left as it is.
type NotificationPreferencesUpdate struct {
	Likes    *bool
	Comments *bool
	Follows  *bool
}

type NotificationStore struct {
	db *sql.DB
}

// fromNotifications is used by every query that reads notifications. $1 is always
// the logged-in user.
//
// It hides the ones that are no longer true or that they can't open: the like was
// taken back, the post was removed, or one of them blocked the other. If that
// changes back, the notification shows again.
const fromNotifications = `
	FROM notifications n
	JOIN users a ON a.id = n.actor_id
	LEFT JOIN posts p ON p.id = n.post_id
	LEFT JOIN comments c ON c.id = n.comment_id
	WHERE n.user_id = $1 AND n.deleted_at IS NULL
		AND a.banned_at IS NULL AND NOT is_blocked($1, a.id)
		AND (p.id IS NULL OR (p.removed_at IS NULL AND can_see_posts($1, p.user_id)))
		AND c.removed_at IS NULL
		AND CASE n.type
			WHEN 'post_like' THEN EXISTS (SELECT 1 FROM post_likes WHERE post_id = n.post_id AND user_id = a.id)
			WHEN 'comment_like' THEN EXISTS (SELECT 1 FROM comment_likes WHERE comment_id = n.comment_id AND user_id = a.id)
			WHEN 'follow' THEN EXISTS (SELECT 1 FROM followers WHERE user_id = a.id AND follower_id = $1)
			WHEN 'follow_accepted' THEN EXISTS (SELECT 1 FROM followers WHERE user_id = $1 AND follower_id = a.id)
			WHEN 'follow_request' THEN EXISTS (SELECT 1 FROM follow_requests WHERE requester_id = a.id AND target_id = $1)
			ELSE true
		END
`

const selectNotifications = `
	SELECT n.id, n.type, a.id, a.username, a.first_name, a.last_name, a.profile_image, n.post_id, n.comment_id,
		LEFT(COALESCE(c.content, p.title, ''), 100), n.read_at IS NOT NULL, n.created_at
` + fromNotifications

// Create saves a notification and returns it, ready to send live. It returns nil if there
// is nothing to send: you did it to yourself, it's turned off, or they already know.
func (s *NotificationStore) Create(ctx context.Context, n NewNotification) (*Notification, error) {
	query := `
		INSERT INTO notifications (user_id, actor_id, type, post_id, comment_id)
		SELECT $1::bigint, $2::bigint, $3::varchar, $4::bigint, $5::bigint
		WHERE $1::bigint <> $2::bigint AND COALESCE((
			SELECT CASE
				WHEN $3::varchar IN ('post_like', 'comment_like') THEN likes
				WHEN $3::varchar IN ('comment', 'reply') THEN comments
				ELSE follows
			END
			FROM notification_preferences WHERE user_id = $1::bigint
		), true)
		ON CONFLICT DO NOTHING
		RETURNING id
	`

	insertCtx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	var id int64
	err := s.db.QueryRowContext(insertCtx, query, n.UserID, n.ActorID, n.Type, n.PostID, n.CommentID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}

	var saved *Notification
	if err == nil {
		saved, err = s.GetByID(ctx, id, n.UserID)
	}
	if errors.Is(notFoundIfDeleted(err), ErrNotFound) {
		return nil, nil // it was deleted in the meantime, or they can't see it
	}

	return saved, err
}

// GetByUser returns the newest first.
func (s *NotificationStore) GetByUser(ctx context.Context, userID int64, unreadOnly bool, page Page) ([]Notification, error) {
	query := selectNotifications + `
		AND (NOT $2 OR n.read_at IS NULL)
		ORDER BY n.id DESC
		LIMIT $3 OFFSET $4
	`

	return queryList(ctx, s.db, scanNotification, query, userID, unreadOnly, page.Limit, page.Offset)
}

// GetByID returns ErrNotFound if the notification belongs to someone else.
func (s *NotificationStore) GetByID(ctx context.Context, notificationID, userID int64) (*Notification, error) {
	list, err := queryList(ctx, s.db, scanNotification, selectNotifications+`AND n.id = $2`, userID, notificationID)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}

	return &list[0], nil
}

func (s *NotificationStore) CountUnread(ctx context.Context, userID int64) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) `+fromNotifications+` AND n.read_at IS NULL`, userID).Scan(&count)
	return count, err
}

// MarkRead keeps the first time it was read.
func (s *NotificationStore) MarkRead(ctx context.Context, notificationID, userID int64) error {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	return oneRow(s.db.ExecContext(ctx, `
		UPDATE notifications SET read_at = COALESCE(read_at, NOW())
		WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
	`, notificationID, userID))
}

func (s *NotificationStore) MarkAllRead(ctx context.Context, userID int64) error {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	_, err := s.db.ExecContext(ctx, `
		UPDATE notifications SET read_at = NOW()
		WHERE user_id = $1 AND read_at IS NULL AND deleted_at IS NULL
	`, userID)
	return err
}

func (s *NotificationStore) Delete(ctx context.Context, notificationID, userID int64) error {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	return oneRow(s.db.ExecContext(ctx, `
		UPDATE notifications SET deleted_at = NOW()
		WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
	`, notificationID, userID))
}

func (s *NotificationStore) DeleteAll(ctx context.Context, userID int64) error {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	_, err := s.db.ExecContext(ctx,
		`UPDATE notifications SET deleted_at = NOW() WHERE user_id = $1 AND deleted_at IS NULL`,
		userID,
	)
	return err
}

func (s *NotificationStore) GetPreferences(ctx context.Context, userID int64) (NotificationPreferences, error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	// Everything is on until they change something
	p := NotificationPreferences{Likes: true, Comments: true, Follows: true}
	err := s.db.QueryRowContext(ctx,
		`SELECT likes, comments, follows FROM notification_preferences WHERE user_id = $1`, userID,
	).Scan(&p.Likes, &p.Comments, &p.Follows)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}

	return p, err
}

func (s *NotificationStore) UpdatePreferences(ctx context.Context, userID int64, u NotificationPreferencesUpdate) (NotificationPreferences, error) {
	query := `
		INSERT INTO notification_preferences AS np (user_id, likes, comments, follows)
		VALUES ($1, COALESCE($2, true), COALESCE($3, true), COALESCE($4, true))
		ON CONFLICT (user_id) DO UPDATE SET
			likes = COALESCE($2, np.likes),
			comments = COALESCE($3, np.comments),
			follows = COALESCE($4, np.follows)
		RETURNING likes, comments, follows
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	var p NotificationPreferences
	err := s.db.QueryRowContext(ctx, query, userID, u.Likes, u.Comments, u.Follows).Scan(&p.Likes, &p.Comments, &p.Follows)
	return p, err
}

func scanNotification(rows *sql.Rows, n *Notification) error {
	err := rows.Scan(
		&n.ID, &n.Type, &n.Actor.ID, &n.Actor.Username, &n.Actor.FirstName, &n.Actor.LastName, &n.Actor.ProfileImage,
		&n.PostID, &n.CommentID, &n.Preview, &n.IsRead, &n.CreatedAt,
	)
	n.Message = n.Actor.Username + " " + notificationText[n.Type]
	return err
}

var notificationText = map[string]string{
	NotificationPostLike:       "liked your post",
	NotificationCommentLike:    "liked your comment",
	NotificationComment:        "commented on your post",
	NotificationReply:          "replied to your comment",
	NotificationFollow:         "started following you",
	NotificationFollowRequest:  "wants to follow you",
	NotificationFollowAccepted: "accepted your follow request",
}
