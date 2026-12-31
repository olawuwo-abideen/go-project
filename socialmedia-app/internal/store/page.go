package store

import (
	"context"
	"database/sql"
)

// Page says which part of a long list to return.
type Page struct {
	Limit  int
	Offset int
}

// queryAuthors runs a query that returns id, username, first_name, last_name and profile_image.
func queryAuthors(ctx context.Context, db *sql.DB, query string, args ...any) ([]Author, error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutDuration)
	defer cancel()

	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	authors := []Author{}
	for rows.Next() {
		var a Author
		if err := rows.Scan(&a.ID, &a.Username, &a.FirstName, &a.LastName, &a.ProfileImage); err != nil {
			return nil, err
		}
		authors = append(authors, a)
	}

	return authors, rows.Err()
}
