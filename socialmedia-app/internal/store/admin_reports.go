package store

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
)

// AdminReport is a report against a user or a comment. The two kinds are kept in
// different tables, so the ID says which one it is: "user-4" or "comment-4".
type AdminReport struct {
	ID           string `json:"id"`
	Type         string `json:"type"`
	ReportedUser Author `json:"reported_user"`
	PostID       *int64 `json:"post_id"`
	CommentID    *int64 `json:"comment_id"`
	Content      string `json:"content"` // the comment that was reported
	Reporter     Author `json:"reporter"`
	Reason       string `json:"reason"`
	Details      string `json:"details"`
	Status       string `json:"status"`
	AdminNote    string `json:"admin_note"`
	CreatedAt    string `json:"created_at"`
}

// ReportFilter narrows the list. An empty field means everything.
type ReportFilter struct {
	Type   string
	Status string
}

const selectReports = `
	SELECT r.id, r.type, r.post_id, r.comment_id, r.content, r.reason, r.details, r.status, r.admin_note, r.created_at,
		target.id, target.username, target.first_name, target.last_name, target.profile_image,
		reporter.id, reporter.username, reporter.first_name, reporter.last_name, reporter.profile_image
	FROM (
		SELECT 'user-' || ur.id AS id, 'user' AS type, NULL::bigint AS post_id, NULL::bigint AS comment_id, '' AS content,
			ur.reason, ur.details, ur.status, ur.admin_note, ur.created_at,
			ur.reported_user_id AS target_id, ur.reporter_id
		FROM user_reports ur
		UNION ALL
		SELECT 'comment-' || cr.id, 'comment', c.post_id, c.id, c.content,
			cr.reason, cr.details, cr.status, cr.admin_note, cr.created_at,
			c.user_id, cr.user_id
		FROM comment_reports cr
		JOIN comments c ON c.id = cr.comment_id
	) r
	JOIN users target ON target.id = r.target_id
	JOIN users reporter ON reporter.id = r.reporter_id
`

// GetReports returns the oldest first, so nobody waits longer than they need to.
func (s *AdminStore) GetReports(ctx context.Context, filter ReportFilter, page Page) ([]AdminReport, error) {
	query := selectReports + `
		WHERE ($1::text = '' OR r.type = $1) AND ($2::text = '' OR r.status = $2)
		ORDER BY r.created_at, r.id
		LIMIT $3 OFFSET $4
	`

	return queryList(ctx, s.db, scanReport, query, filter.Type, filter.Status, page.Limit, page.Offset)
}

func (s *AdminStore) GetReport(ctx context.Context, reportID string) (*AdminReport, error) {
	reports, err := queryList(ctx, s.db, scanReport, selectReports+`WHERE r.id = $1`, reportID)
	if err != nil {
		return nil, err
	}
	if len(reports) == 0 {
		return nil, ErrNotFound
	}

	return &reports[0], nil
}

// UpdateReport changes the status. A nil note leaves the old note as it is.
func (s *AdminStore) UpdateReport(ctx context.Context, reportID, status string, note *string, entry AuditEntry) error {
	kind, number, _ := strings.Cut(reportID, "-")
	id, err := strconv.ParseInt(number, 10, 64)
	if err != nil {
		return ErrNotFound
	}

	var query string
	switch kind {
	case "user":
		query = `UPDATE user_reports SET status = $2, admin_note = COALESCE($3, admin_note) WHERE id = $1`
	case "comment":
		query = `UPDATE comment_reports SET status = $2, admin_note = COALESCE($3, admin_note) WHERE id = $1`
	default:
		return ErrNotFound
	}

	return s.change(ctx, entry, func(ctx context.Context, tx *sql.Tx) error {
		return oneRow(tx.ExecContext(ctx, query, id, status, note))
	})
}

func scanReport(rows *sql.Rows, r *AdminReport) error {
	return rows.Scan(
		&r.ID, &r.Type, &r.PostID, &r.CommentID, &r.Content, &r.Reason, &r.Details, &r.Status, &r.AdminNote, &r.CreatedAt,
		&r.ReportedUser.ID, &r.ReportedUser.Username, &r.ReportedUser.FirstName, &r.ReportedUser.LastName, &r.ReportedUser.ProfileImage,
		&r.Reporter.ID, &r.Reporter.Username, &r.Reporter.FirstName, &r.Reporter.LastName, &r.Reporter.ProfileImage,
	)
}
