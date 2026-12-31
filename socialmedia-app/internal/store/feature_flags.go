package store

import (
	"context"
	"database/sql"
	"errors"
)

// FeatureFlag turns part of the app on or off without a new release.
type FeatureFlag struct {
	ID          int64  `json:"id"`
	Key         string `json:"key"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
	UpdatedAt   string `json:"updated_at"`
}

func (s *AdminStore) GetFeatureFlags(ctx context.Context) ([]FeatureFlag, error) {
	return queryList(ctx, s.db, func(rows *sql.Rows, f *FeatureFlag) error {
		return rows.Scan(&f.ID, &f.Key, &f.Description, &f.Enabled, &f.UpdatedAt)
	}, `SELECT id, key, description, enabled, updated_at FROM feature_flags ORDER BY id`)
}

func (s *AdminStore) UpdateFeatureFlag(ctx context.Context, flagID int64, enabled bool, entry AuditEntry) (*FeatureFlag, error) {
	query := `
		UPDATE feature_flags SET enabled = $2, updated_at = NOW() WHERE id = $1
		RETURNING id, key, description, enabled, updated_at
	`

	f := &FeatureFlag{}
	err := s.change(ctx, entry, func(ctx context.Context, tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, query, flagID, enabled).Scan(&f.ID, &f.Key, &f.Description, &f.Enabled, &f.UpdatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	if err != nil {
		return nil, err
	}

	return f, nil
}

// IsFeatureEnabled treats a flag that doesn't exist as on.
func (s *AdminStore) IsFeatureEnabled(ctx context.Context, key string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	var enabled bool
	err := s.db.QueryRowContext(ctx, `SELECT enabled FROM feature_flags WHERE key = $1`, key).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}

	return enabled, err
}
