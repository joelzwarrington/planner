package db

import (
	"context"
	"database/sql"
	"errors"
)

// Preference returns a user's choice for a preference, or an empty string if they
// didn't make one.
func (db *DB) Preference(ctx context.Context, userID, name string) (value string, err error) {
	err = db.span(ctx, "get preference", func(ctx context.Context) error {
		err := db.sql.QueryRowContext(ctx, "SELECT value FROM preferences WHERE user_id = ? AND name = ?", userID, name).Scan(&value)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	})
	return value, err
}

// SetPreference saves a user's choice for a preference.
func (db *DB) SetPreference(ctx context.Context, userID, name, value string) error {
	return db.span(ctx, "set preference", func(ctx context.Context) error {
		_, err := db.sql.ExecContext(ctx, `
			INSERT INTO preferences (user_id, name, value) VALUES (?, ?, ?)
			ON CONFLICT DO UPDATE SET value = excluded.value`, userID, name, value)
		return err
	})
}
