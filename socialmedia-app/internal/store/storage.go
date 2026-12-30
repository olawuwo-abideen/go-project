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
		Delete(context.Context, int64) error
		Update(context.Context, *Post) error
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
		DeleteAccount(ctx context.Context, userID int64, code string) (imageKey string, err error)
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
		GetUsers(ctx context.Context, postID int64, page Page) ([]Author, error)
	}
	Followers interface {
		// followedID is the other person, userID is the logged-in user
		Follow(ctx context.Context, followedID, userID int64) error
		Unfollow(ctx context.Context, followedID, userID int64) error
		GetFollowers(ctx context.Context, userID int64, page Page) ([]Author, error)
		GetFollowing(ctx context.Context, userID int64, page Page) ([]Author, error)
	}
	Roles interface {
		GetByName(context.Context, string) (*Role, error)
	}
}

func NewStorage(db *sql.DB) Storage {
	return Storage{
		Posts:     &PostStore{db},
		Users:     &UserStore{db},
		Sessions:  &SessionStore{db},
		Profiles:  &ProfileStore{db},
		TwoFactor: &TwoFactorStore{db},
		Comments:  &CommentStore{db},
		Likes:     &LikeStore{db},
		Followers: &FollowerStore{db},
		Roles:     &RoleStore{db},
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
