package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrCannotMessage means the other person was blocked, banned or deleted.
// It never says which one.
var ErrCannotMessage = errors.New("you can't message this user")

type Conversation struct {
	ID int64 `json:"id"`
	// The other person. It is null if they deleted their account.
	User *Author `json:"user"`
	// False if one of you blocked the other, or their account is gone
	CanMessage  bool     `json:"can_message"`
	LastMessage *Message `json:"last_message"`
	UnreadCount int      `json:"unread_count"`
	// The other person has read everything up to this message
	SeenMessageID int64  `json:"seen_message_id"`
	CreatedAt     string `json:"created_at"`
}

type Message struct {
	ID             int64       `json:"id"`
	ConversationID int64       `json:"conversation_id"`
	SenderID       int64       `json:"sender_id"`
	Content        string      `json:"content"`
	Attachment     *Attachment `json:"attachment"`          // null for a normal message
	ClientID       string      `json:"client_id,omitempty"` // only shown to the sender
	CreatedAt      string      `json:"created_at"`
}

type ConversationStore struct {
	db *sql.DB
}

// $1 is always the logged-in user. The first join means they must be a member.
const selectConversations = `
	SELECT c.id, c.created_at,
		u.id, u.username, u.first_name, u.last_name, u.profile_image,
		` + canMessage + ` AS can_message,
		CASE WHEN ` + canMessage + ` THEN other.last_read_message_id ELSE 0 END,
		last.id, last.sender_id, last.content, last.created_at, last.attachment,
		(SELECT COUNT(*) FROM messages m
			WHERE m.conversation_id = c.id AND m.id > me.last_read_message_id AND m.sender_id <> $1)
	FROM conversations c
	JOIN conversation_members me ON me.conversation_id = c.id AND me.user_id = $1
	LEFT JOIN conversation_members other ON other.conversation_id = c.id AND other.user_id <> $1
	LEFT JOIN users u ON u.id = other.user_id
	LEFT JOIN LATERAL (
		SELECT id, sender_id, content, created_at, attachment FROM messages m
		WHERE m.conversation_id = c.id
		ORDER BY m.id DESC LIMIT 1
	) last ON true
`

// canMessage is the one rule for who can get your messages. u is the other person.
const canMessage = `(u.id IS NOT NULL AND u.is_active AND u.banned_at IS NULL AND NOT is_blocked($1, u.id))`

// OpenDirect returns the private chat between two people, and makes it the first time.
func (s *ConversationStore) OpenDirect(ctx context.Context, userID, otherID int64) (conversationID int64, created bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	// Lowest ID first, so both people get the same key
	key := fmt.Sprintf("%d:%d", min(userID, otherID), max(userID, otherID))

	err = withTx(s.db, ctx, func(tx *sql.Tx) error {
		query := `
			INSERT INTO conversations (direct_key, created_by) VALUES ($1, $2)
			ON CONFLICT (direct_key) DO NOTHING
			RETURNING id
		`
		err := tx.QueryRowContext(ctx, query, key, userID).Scan(&conversationID)
		if errors.Is(err, sql.ErrNoRows) {
			// They already have a chat
			return tx.QueryRowContext(ctx, `SELECT id FROM conversations WHERE direct_key = $1`, key).Scan(&conversationID)
		}
		if err != nil {
			return err
		}

		created = true
		_, err = tx.ExecContext(ctx,
			`INSERT INTO conversation_members (conversation_id, user_id) VALUES ($1, $2), ($1, $3)`,
			conversationID, userID, otherID,
		)
		return notFoundIfDeleted(err)
	})

	return conversationID, created, err
}

// GetByUser returns the user's chats, with the latest message at the top.
// An empty chat only shows for the person who started it.
func (s *ConversationStore) GetByUser(ctx context.Context, userID int64, page Page) ([]Conversation, error) {
	query := selectConversations + `
		WHERE last.id IS NOT NULL OR c.created_by = $1
		ORDER BY COALESCE(last.created_at, c.created_at) DESC, COALESCE(last.id, 0) DESC, c.id DESC
		LIMIT $2 OFFSET $3
	`

	return queryList(ctx, s.db, scanConversation, query, userID, page.Limit, page.Offset)
}

// GetByID returns ErrNotFound if the user isn't in the conversation.
func (s *ConversationStore) GetByID(ctx context.Context, conversationID, userID int64) (*Conversation, error) {
	list, err := queryList(ctx, s.db, scanConversation, selectConversations+`WHERE c.id = $2`, userID, conversationID)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}

	return &list[0], nil
}

// GetReachableMembers returns the other people in the conversation who can hear
// from this user. It returns ErrNotFound if the user isn't in the conversation.
func (s *ConversationStore) GetReachableMembers(ctx context.Context, conversationID, userID int64) ([]int64, error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	var members []int64
	err := withTx(s.db, ctx, func(tx *sql.Tx) error {
		if err := checkMember(ctx, tx, conversationID, userID, ""); err != nil {
			return err
		}

		var err error
		members, err = reachableMembers(ctx, tx, conversationID, userID)
		return err
	})

	return members, err
}

func scanConversation(rows *sql.Rows, c *Conversation) error {
	var (
		otherID, seenID, lastID, lastSender  sql.NullInt64
		username, firstName, lastName, image sql.NullString
		content, sentAt                      sql.NullString
		attachment                           *Attachment
	)

	err := rows.Scan(
		&c.ID, &c.CreatedAt,
		&otherID, &username, &firstName, &lastName, &image,
		&c.CanMessage, &seenID,
		&lastID, &lastSender, &content, &sentAt, &attachment,
		&c.UnreadCount,
	)
	if err != nil {
		return err
	}

	c.SeenMessageID = seenID.Int64
	if otherID.Valid {
		c.User = &Author{ID: otherID.Int64, Username: username.String, FirstName: firstName.String, LastName: lastName.String, ProfileImage: FileKey(image.String)}
	}
	if lastID.Valid {
		c.LastMessage = &Message{
			ID:             lastID.Int64,
			ConversationID: c.ID,
			SenderID:       lastSender.Int64,
			Content:        content.String,
			Attachment:     attachment,
			CreatedAt:      sentAt.String,
		}
	}

	return nil
}
