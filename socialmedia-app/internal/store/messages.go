package store

import (
	"context"
	"database/sql"
	"errors"
)

// SendMessage saves a message and returns who should get it live.
//
// If the same client_id was already saved, it fills in the saved message and returns
// nobody, because they were told the first time.
func (s *ConversationStore) SendMessage(ctx context.Context, m *Message) (recipients []int64, err error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	err = withTx(s.db, ctx, func(tx *sql.Tx) error {
		// Locking the conversation saves its messages one at a time, so a message
		// with a lower ID can never show up after a higher one.
		if err := checkMember(ctx, tx, m.ConversationID, m.SenderID, "FOR UPDATE OF c"); err != nil {
			return err
		}

		if m.ClientID != "" {
			query := `
				SELECT id, content, attachment, created_at FROM messages
				WHERE conversation_id = $1 AND sender_id = $2 AND client_id = $3
			`
			err := tx.QueryRowContext(ctx, query, m.ConversationID, m.SenderID, m.ClientID).Scan(&m.ID, &m.Content, &m.Attachment, &m.CreatedAt)
			if !errors.Is(err, sql.ErrNoRows) {
				return err // nil if we found it
			}
		}

		var err error
		recipients, err = reachableMembers(ctx, tx, m.ConversationID, m.SenderID)
		if err != nil {
			return err
		}
		if len(recipients) == 0 {
			return ErrCannotMessage
		}

		query := `
			INSERT INTO messages (conversation_id, sender_id, content, client_id, attachment)
			VALUES ($1, $2, $3, NULLIF($4, ''), $5)
			RETURNING id, created_at
		`
		err = tx.QueryRowContext(ctx, query, m.ConversationID, m.SenderID, m.Content, m.ClientID, m.Attachment).Scan(&m.ID, &m.CreatedAt)
		if err != nil {
			return err
		}

		// You have read everything above your own message
		_, err = tx.ExecContext(ctx,
			`UPDATE conversation_members SET last_read_message_id = $3 WHERE conversation_id = $1 AND user_id = $2`,
			m.ConversationID, m.SenderID, m.ID,
		)
		return err
	})

	return recipients, err
}

// GetMessages returns the newest messages first. To load older ones, pass the ID of the
// oldest message you have as beforeID. 0 starts from the newest.
//
// This is better than an offset for a chat, because new messages would move the pages.
func (s *ConversationStore) GetMessages(ctx context.Context, conversationID, userID, beforeID int64, limit int) ([]Message, error) {
	query := `
		SELECT m.id, m.conversation_id, m.sender_id, m.content, m.attachment, m.created_at,
			CASE WHEN m.sender_id = $2 THEN COALESCE(m.client_id, '') ELSE '' END
		FROM messages m
		JOIN conversation_members me ON me.conversation_id = m.conversation_id AND me.user_id = $2
		WHERE m.conversation_id = $1 AND ($3::bigint = 0 OR m.id < $3)
		ORDER BY m.id DESC
		LIMIT $4
	`

	return queryList(ctx, s.db, func(rows *sql.Rows, m *Message) error {
		return rows.Scan(&m.ID, &m.ConversationID, &m.SenderID, &m.Content, &m.Attachment, &m.CreatedAt, &m.ClientID)
	}, query, conversationID, userID, beforeID, limit)
}

// MarkRead marks everything up to this message as read. It never goes backwards.
// It returns ErrNotFound if the message isn't in a conversation the user is in.
func (s *ConversationStore) MarkRead(ctx context.Context, conversationID, userID, messageID int64) error {
	query := `
		UPDATE conversation_members
		SET last_read_message_id = GREATEST(last_read_message_id, $3)
		WHERE conversation_id = $1 AND user_id = $2
			AND EXISTS (SELECT 1 FROM messages WHERE id = $3 AND conversation_id = $1)
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	return oneRow(s.db.ExecContext(ctx, query, conversationID, userID, messageID))
}

// checkMember returns ErrNotFound if the user isn't in the conversation.
func checkMember(ctx context.Context, tx *sql.Tx, conversationID, userID int64, lock string) error {
	query := `
		SELECT c.id FROM conversations c
		JOIN conversation_members cm ON cm.conversation_id = c.id
		WHERE c.id = $1 AND cm.user_id = $2
	` + lock

	var id int64
	err := tx.QueryRowContext(ctx, query, conversationID, userID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}

	return err
}

func reachableMembers(ctx context.Context, tx *sql.Tx, conversationID, userID int64) ([]int64, error) {
	query := `
		SELECT u.id FROM conversation_members cm
		JOIN users u ON u.id = cm.user_id
		WHERE cm.conversation_id = $2 AND u.id <> $1 AND ` + canMessage

	rows, err := tx.QueryContext(ctx, query, userID, conversationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}

	return ids, rows.Err()
}
