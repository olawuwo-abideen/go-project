package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// AdminStore holds everything the admin area can do.
type AdminStore struct {
	db *sql.DB
}

// AuditEntry describes something an admin did.
type AuditEntry struct {
	AdminEmail string
	Action     string
	TargetType string
	TargetID   string
	Details    map[string]any
	IP         string
}

type AuditLog struct {
	ID         int64           `json:"id"`
	AdminEmail string          `json:"admin_email"`
	Action     string          `json:"action"`
	TargetType string          `json:"target_type"`
	TargetID   string          `json:"target_id"`
	Details    json.RawMessage `json:"details" swaggertype:"object"`
	IP         string          `json:"ip"`
	CreatedAt  string          `json:"created_at"`
}

// CreateSession saves an admin login and clears out expired ones.
func (s *AdminStore) CreateSession(ctx context.Context, sessionID string, exp time.Duration, entry AuditEntry) error {
	return s.change(ctx, entry, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM admin_sessions WHERE expiry <= $1`, time.Now()); err != nil {
			return err
		}

		_, err := tx.ExecContext(ctx,
			`INSERT INTO admin_sessions (id, email, expiry) VALUES ($1, $2, $3)`,
			sessionID, entry.AdminEmail, time.Now().Add(exp),
		)
		return err
	})
}

func (s *AdminStore) IsSessionValid(ctx context.Context, sessionID, email string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	query := `SELECT EXISTS (SELECT 1 FROM admin_sessions WHERE id = $1 AND email = $2 AND expiry > $3)`

	var valid bool
	err := s.db.QueryRowContext(ctx, query, sessionID, email, time.Now()).Scan(&valid)
	return valid, err
}

func (s *AdminStore) DeleteSession(ctx context.Context, sessionID string, entry AuditEntry) error {
	return s.change(ctx, entry, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM admin_sessions WHERE id = $1`, sessionID)
		return err
	})
}

// Log saves an entry by itself, for things that change nothing, like a failed login.
func (s *AdminStore) Log(ctx context.Context, entry AuditEntry) error {
	return s.change(ctx, entry, func(context.Context, *sql.Tx) error { return nil })
}

// GetAuditLogs returns what admins have done, newest first. An empty action means all of them.
func (s *AdminStore) GetAuditLogs(ctx context.Context, action string, page Page) ([]AuditLog, error) {
	query := `
		SELECT id, admin_email, action, target_type, target_id, details, ip, created_at
		FROM admin_audit_logs
		WHERE $1::text = '' OR action = $1
		ORDER BY id DESC
		LIMIT $2 OFFSET $3
	`

	return queryList(ctx, s.db, func(rows *sql.Rows, l *AuditLog) error {
		return rows.Scan(&l.ID, &l.AdminEmail, &l.Action, &l.TargetType, &l.TargetID, &l.Details, &l.IP, &l.CreatedAt)
	}, query, action, page.Limit, page.Offset)
}

// change runs fn and writes the audit log together, so nothing can be changed
// without a record of who did it.
func (s *AdminStore) change(ctx context.Context, entry AuditEntry, fn func(context.Context, *sql.Tx) error) error {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	return withTx(s.db, ctx, func(tx *sql.Tx) error {
		if err := fn(ctx, tx); err != nil {
			return err
		}

		details := []byte("{}")
		if len(entry.Details) > 0 {
			var err error
			if details, err = json.Marshal(entry.Details); err != nil {
				return err
			}
		}

		query := `
			INSERT INTO admin_audit_logs (admin_email, action, target_type, target_id, details, ip)
			VALUES ($1, $2, $3, $4, $5, $6)
		`
		_, err := tx.ExecContext(ctx, query,
			entry.AdminEmail, entry.Action, entry.TargetType, entry.TargetID, string(details), entry.IP,
		)
		return err
	})
}

// queryList runs a query and reads each row with scan. It never returns nil, so an
// empty list is sent as [] and not null.
func queryList[T any](ctx context.Context, db *sql.DB, scan func(*sql.Rows, *T) error, query string, args ...any) ([]T, error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []T{}
	for rows.Next() {
		var item T
		if err := scan(rows, &item); err != nil {
			return nil, err
		}
		list = append(list, item)
	}

	return list, rows.Err()
}

// oneRow returns ErrNotFound if the query didn't change anything.
func oneRow(res sql.Result, err error) error {
	if err != nil {
		return err
	}

	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrNotFound
	}

	return nil
}
