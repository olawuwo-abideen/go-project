package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/lib/pq"
)

// UserReport is a report made against another user.
type UserReport struct {
	ID             int64  `json:"id"`
	ReportedUserID int64  `json:"reported_user_id"`
	ReportedUser   Author `json:"reported_user"`
	Reason         string `json:"reason"`
	Details        string `json:"details"`
	Status         string `json:"status"`
	CreatedAt      string `json:"created_at"`
}

type UserReportStore struct {
	db *sql.DB
}

const selectUserReports = `
	SELECT r.id, r.reported_user_id, u.id, u.username, u.first_name, u.last_name, u.profile_image,
		r.reason, r.details, r.status, r.created_at
	FROM user_reports r
	JOIN users u ON u.id = r.reported_user_id
`

// Create saves the report and returns its ID. Each user can report another user once.
func (s *UserReportStore) Create(ctx context.Context, reporterID, reportedUserID int64, reason, details string) (int64, error) {
	query := `
		INSERT INTO user_reports (reporter_id, reported_user_id, reason, details)
		VALUES ($1, $2, $3, $4)
		RETURNING id
	`

	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	var id int64
	err := s.db.QueryRowContext(ctx, query, reporterID, reportedUserID, reason, details).Scan(&id)

	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" {
		return 0, ErrConflict
	}

	return id, notFoundIfDeleted(err)
}

// GetByReporter returns the reports this user has sent, newest first.
func (s *UserReportStore) GetByReporter(ctx context.Context, reporterID int64, page Page) ([]UserReport, error) {
	query := selectUserReports + `
		WHERE r.reporter_id = $1
		ORDER BY r.created_at DESC, r.id DESC
		LIMIT $2 OFFSET $3
	`

	return s.list(ctx, query, reporterID, page.Limit, page.Offset)
}

// GetByID only finds the report if this user sent it.
func (s *UserReportStore) GetByID(ctx context.Context, reportID, reporterID int64) (*UserReport, error) {
	reports, err := s.list(ctx, selectUserReports+`WHERE r.id = $1 AND r.reporter_id = $2`, reportID, reporterID)
	if err != nil {
		return nil, err
	}
	if len(reports) == 0 {
		return nil, ErrNotFound
	}

	return &reports[0], nil
}

func (s *UserReportStore) list(ctx context.Context, query string, args ...any) ([]UserReport, error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	reports := []UserReport{}
	for rows.Next() {
		var r UserReport
		err := rows.Scan(
			&r.ID,
			&r.ReportedUserID,
			&r.ReportedUser.ID,
			&r.ReportedUser.Username,
			&r.ReportedUser.FirstName,
			&r.ReportedUser.LastName,
			&r.ReportedUser.ProfileImage,
			&r.Reason,
			&r.Details,
			&r.Status,
			&r.CreatedAt,
		)
		if err != nil {
			return nil, err
		}
		reports = append(reports, r)
	}

	return reports, rows.Err()
}
