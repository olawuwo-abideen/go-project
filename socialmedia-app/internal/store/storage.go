package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var (
	ErrNotFound          = errors.New("resource not found")
	ErrConflict          = errors.New("resource already exists")
	QueryTimeoutDuration = time.Second * 5
)

type Storage struct {
	Posts interface {
		GetByID(context.Context, int64) (*Post, error)
		Create(context.Context, *Post) error
		Delete(ctx context.Context, postID int64) (imageKeys []string, err error)
		Update(context.Context, *Post) error
		AddImage(ctx context.Context, postID int64, key string) (*PostImage, error)
		DeleteImage(ctx context.Context, postID, imageID int64) (key string, err error)
		GetUserFeed(context.Context, int64, PaginatedFeedQuery) ([]PostWithMetadata, error)
		GetByUserID(ctx context.Context, userID, viewerID int64, fq PaginatedFeedQuery) ([]PostWithMetadata, error)
		GetPersonalisedFeed(ctx context.Context, viewerID int64, page Page) ([]PostWithMetadata, error)
		GetTrendingFeed(ctx context.Context, viewerID int64, page Page) ([]PostWithMetadata, error)
		GetLatestFeed(ctx context.Context, viewerID int64, page Page) ([]PostWithMetadata, error)
	}
	Users interface {
		GetByID(context.Context, int64) (*User, error)
		GetByEmail(context.Context, string) (*User, error)
		Create(context.Context, *sql.Tx, *User) error
		CreateAndInvite(ctx context.Context, user *User, token string, exp time.Duration) error
		Activate(context.Context, string) error
		Delete(context.Context, int64) error
		RenewInvitation(ctx context.Context, email, hashedToken string, exp time.Duration) (*User, error)
		CreatePasswordReset(ctx context.Context, email, hashedToken string, exp time.Duration) (*User, error)
		ResetPassword(ctx context.Context, token, newPassword string) error
	}
	Sessions interface {
		Create(ctx context.Context, sessionID string, userID int64, exp time.Duration) error
		IsValid(ctx context.Context, sessionID string, userID int64) (bool, error)
		Delete(ctx context.Context, sessionID string) error
	}
	Profiles interface {
		Get(ctx context.Context, userID int64) (*Profile, error)
		Update(ctx context.Context, userID int64, update ProfileUpdate) error
		SetImage(ctx context.Context, userID int64, key string) (oldKey string, err error)
		SaveDeletionCode(ctx context.Context, userID int64, code string, exp time.Duration) error
		CancelDeletionCode(ctx context.Context, userID int64) error
		DeleteAccount(ctx context.Context, userID int64, code string) (fileKeys []string, err error)
	}
	TwoFactor interface {
		IsEnabled(ctx context.Context, userID int64) (bool, error)
		SaveSecret(ctx context.Context, userID int64, secret string) error
		Enable(ctx context.Context, userID int64) error
		Disable(ctx context.Context, userID int64) error
		StartAttempt(ctx context.Context, userID int64) (secret string, err error)
		FinishAttempt(ctx context.Context, userID, step int64) error
	}
	Comments interface {
		Create(context.Context, *Comment) error
		GetByPostID(ctx context.Context, postID, viewerID int64, page Page) ([]Comment, error)
		GetReplies(ctx context.Context, commentID, viewerID int64, page Page) ([]Comment, error)
		GetByID(ctx context.Context, postID, commentID, viewerID int64) (*Comment, error)
		CountByPostID(ctx context.Context, postID int64) (int, error)
		Delete(ctx context.Context, commentID int64) error
		Like(ctx context.Context, commentID, userID int64) error
		Unlike(ctx context.Context, commentID, userID int64) error
		Report(ctx context.Context, commentID, userID int64, reason, details string) error
	}
	Likes interface {
		Like(ctx context.Context, postID, userID int64) error
		Unlike(ctx context.Context, postID, userID int64) error
		Get(ctx context.Context, postID, userID int64) (count int, likedByMe bool, err error)
		GetUsers(ctx context.Context, postID, viewerID int64, page Page) ([]Author, error)
	}
	Followers interface {
		// followedID is the other person, userID is the logged-in user
		Follow(ctx context.Context, followedID, userID int64) error
		Unfollow(ctx context.Context, followedID, userID int64) error
		GetFollowers(ctx context.Context, userID, viewerID int64, page Page) ([]Author, error)
		GetFollowing(ctx context.Context, userID, viewerID int64, page Page) ([]Author, error)
	}
	Relationships interface {
		Get(ctx context.Context, viewerID, userID int64) (Relationship, error)
		Block(ctx context.Context, blockerID, blockedID int64) error
		Unblock(ctx context.Context, blockerID, blockedID int64) error
		GetBlocked(ctx context.Context, userID int64, page Page) ([]Author, error)
		SetPrivate(ctx context.Context, userID int64, private bool) error
		RequestFollow(ctx context.Context, requesterID, targetID int64) error
		GetFollowRequests(ctx context.Context, userID int64, page Page) ([]Author, error)
		AcceptFollowRequest(ctx context.Context, userID, requesterID int64) error
		DeleteFollowRequest(ctx context.Context, requesterID, targetID int64) error
	}
	UserReports interface {
		Create(ctx context.Context, reporterID, reportedUserID int64, reason, details string) (int64, error)
		GetByReporter(ctx context.Context, reporterID int64, page Page) ([]UserReport, error)
		GetByID(ctx context.Context, reportID, reporterID int64) (*UserReport, error)
	}
	Notifications interface {
		Create(ctx context.Context, n NewNotification) (*Notification, error)
		GetByUser(ctx context.Context, userID int64, unreadOnly bool, page Page) ([]Notification, error)
		GetByID(ctx context.Context, notificationID, userID int64) (*Notification, error)
		CountUnread(ctx context.Context, userID int64) (int, error)
		MarkRead(ctx context.Context, notificationID, userID int64) error
		MarkAllRead(ctx context.Context, userID int64) error
		Delete(ctx context.Context, notificationID, userID int64) error
		DeleteAll(ctx context.Context, userID int64) error
		GetPreferences(ctx context.Context, userID int64) (NotificationPreferences, error)
		UpdatePreferences(ctx context.Context, userID int64, update NotificationPreferencesUpdate) (NotificationPreferences, error)
	}
	Conversations interface {
		OpenDirect(ctx context.Context, userID, otherID int64) (conversationID int64, created bool, err error)
		GetByUser(ctx context.Context, userID int64, page Page) ([]Conversation, error)
		GetByID(ctx context.Context, conversationID, userID int64) (*Conversation, error)
		GetReachableMembers(ctx context.Context, conversationID, userID int64) ([]int64, error)
		SendMessage(ctx context.Context, m *Message) (recipients []int64, err error)
		GetMessages(ctx context.Context, conversationID, userID, beforeID int64, limit int) ([]Message, error)
		MarkRead(ctx context.Context, conversationID, userID, messageID int64) error
	}
	Admin interface {
		CreateSession(ctx context.Context, sessionID string, exp time.Duration, entry AuditEntry) error
		IsSessionValid(ctx context.Context, sessionID, email string) (bool, error)
		DeleteSession(ctx context.Context, sessionID string, entry AuditEntry) error
		Log(ctx context.Context, entry AuditEntry) error
		GetAuditLogs(ctx context.Context, action string, page Page) ([]AuditLog, error)

		GetReports(ctx context.Context, filter ReportFilter, page Page) ([]AdminReport, error)
		GetReport(ctx context.Context, reportID string) (*AdminReport, error)
		UpdateReport(ctx context.Context, reportID, status string, note *string, entry AuditEntry) error

		GetUsers(ctx context.Context, filter UserFilter, page Page) ([]AdminUser, error)
		GetUser(ctx context.Context, userID int64) (*AdminUserDetails, error)
		UpdateUser(ctx context.Context, userID int64, update AdminUserUpdate, entry AuditEntry) error
		SuspendUser(ctx context.Context, userID int64, until time.Time, reason string, entry AuditEntry) error
		BanUser(ctx context.Context, userID int64, reason string, entry AuditEntry) error
		GetAccountStatus(ctx context.Context, userID int64) (AccountStatus, error)

		GetPosts(ctx context.Context, filter ContentFilter, page Page) ([]AdminPost, error)
		GetComments(ctx context.Context, filter ContentFilter, page Page) ([]AdminComment, error)
		RemovePost(ctx context.Context, postID int64, reason string, entry AuditEntry) error
		RemoveComment(ctx context.Context, commentID int64, reason string, entry AuditEntry) error

		GetStats(ctx context.Context) (*DashboardStats, error)
		GetMetrics(ctx context.Context, days int) ([]DailyMetrics, error)
		Ping(ctx context.Context) (time.Duration, error)

		GetFeatureFlags(ctx context.Context) ([]FeatureFlag, error)
		UpdateFeatureFlag(ctx context.Context, flagID int64, enabled bool, entry AuditEntry) (*FeatureFlag, error)
		IsFeatureEnabled(ctx context.Context, key string) (bool, error)
	}
	Roles interface {
		GetByName(context.Context, string) (*Role, error)
	}
}

func NewStorage(db *sql.DB) Storage {
	return Storage{
		Posts:         &PostStore{db},
		Users:         &UserStore{db},
		Sessions:      &SessionStore{db},
		Profiles:      &ProfileStore{db},
		TwoFactor:     &TwoFactorStore{db},
		Comments:      &CommentStore{db},
		Likes:         &LikeStore{db},
		Followers:     &FollowerStore{db},
		Relationships: &RelationshipStore{db},
		UserReports:   &UserReportStore{db},
		Conversations: &ConversationStore{db},
		Notifications: &NotificationStore{db},
		Admin:         &AdminStore{db},
		Roles:         &RoleStore{db},
	}
}

func withTx(db *sql.DB, ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}

	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}

	return tx.Commit()
}
