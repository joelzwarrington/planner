// Package db stores the accounts, spaces and items of plannerd in SQLite.
package db

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	_ "modernc.org/sqlite" // the database driver

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/syncer"
)

// TokenLifetime is how long tokens work for after they were last used.
const TokenLifetime = 90 * 24 * time.Hour

// Members can use a space, and only its owner can also manage it. Each space has one
// owner.
const (
	RoleOwner  = "owner"
	RoleMember = "member"
)

// MaxSpaces is how many spaces a user can have access to.
const MaxSpaces = 50

// The version of the schema, held in the database's user_version.
const schemaVersion = 4

// Items belong to a space, and members give users access to it. The history has
// every version of every item, including the current one. A version that deleted
// the item has no text.
//
// Sessions are for browsers. One without a verified_at is from a recovery code,
// and can only add a passkey. Tokens are for the CLI, which gets one from a
// cli_login that has a user_id, meaning that they approved it.
//
// An invite is deleted once someone uses it to become a member.
//
// Preferences only have what a user chose, not the defaults.
const schema = `
CREATE TABLE users (
	id         TEXT PRIMARY KEY,
	name       TEXT NOT NULL,
	created_at TEXT NOT NULL
) STRICT;

CREATE TABLE passkeys (
	id         BLOB PRIMARY KEY,
	user_id    TEXT NOT NULL REFERENCES users (id),
	name       TEXT NOT NULL,
	credential TEXT NOT NULL,
	created_at TEXT NOT NULL,
	used_at    TEXT NOT NULL
) STRICT;
CREATE INDEX passkeys_user ON passkeys (user_id);

CREATE TABLE sessions (
	hash        BLOB PRIMARY KEY,
	user_id     TEXT NOT NULL REFERENCES users (id),
	passkey_id  BLOB REFERENCES passkeys (id),
	verified_at TEXT NOT NULL,
	expires_at  TEXT NOT NULL
) STRICT;
CREATE INDEX sessions_passkey ON sessions (passkey_id);

CREATE TABLE recovery_codes (
	hash    BLOB PRIMARY KEY,
	user_id TEXT NOT NULL REFERENCES users (id)
) STRICT;
CREATE INDEX recovery_codes_user ON recovery_codes (user_id);

CREATE TABLE cli_logins (
	hash       BLOB PRIMARY KEY,
	code       TEXT NOT NULL UNIQUE,
	computer   TEXT NOT NULL,
	address    TEXT NOT NULL,
	user_id    TEXT REFERENCES users (id),
	denied     INTEGER NOT NULL DEFAULT 0,
	expires_at TEXT NOT NULL
) STRICT;

CREATE TABLE tokens (
	hash       BLOB PRIMARY KEY,
	id         TEXT NOT NULL UNIQUE,
	user_id    TEXT NOT NULL REFERENCES users (id),
	computer   TEXT NOT NULL,
	created_at TEXT NOT NULL,
	used_at    TEXT NOT NULL
) STRICT;
CREATE INDEX tokens_user ON tokens (user_id);

CREATE TABLE spaces (
	id         TEXT PRIMARY KEY,
	name       TEXT NOT NULL,
	created_at TEXT NOT NULL
) STRICT;

CREATE TABLE members (
	space_id TEXT NOT NULL REFERENCES spaces (id),
	user_id  TEXT NOT NULL REFERENCES users (id),
	role     TEXT NOT NULL,
	PRIMARY KEY (space_id, user_id)
) STRICT;
CREATE INDEX members_user ON members (user_id);

CREATE TABLE history (
	seq        INTEGER PRIMARY KEY AUTOINCREMENT,
	revision   TEXT NOT NULL UNIQUE,
	space_id   TEXT NOT NULL REFERENCES spaces (id),
	kind       TEXT NOT NULL,
	item_id    TEXT NOT NULL,
	text       TEXT,
	user_id    TEXT NOT NULL REFERENCES users (id),
	created_at TEXT NOT NULL
) STRICT;

CREATE TABLE items (
	space_id TEXT NOT NULL REFERENCES spaces (id),
	kind     TEXT NOT NULL,
	id       TEXT NOT NULL,
	seq      INTEGER NOT NULL REFERENCES history (seq),
	PRIMARY KEY (space_id, kind, id)
) STRICT;
CREATE INDEX items_seq ON items (space_id, kind, seq);
` + invitesSchema + preferencesSchema

// Added in version 3.
const invitesSchema = `
CREATE TABLE invites (
	hash       BLOB PRIMARY KEY,
	id         TEXT NOT NULL UNIQUE,
	space_id   TEXT NOT NULL REFERENCES spaces (id),
	created_at TEXT NOT NULL,
	expires_at TEXT NOT NULL
) STRICT;
CREATE INDEX invites_space ON invites (space_id);
`

// Added in version 4.
const preferencesSchema = `
CREATE TABLE preferences (
	user_id TEXT NOT NULL REFERENCES users (id),
	name    TEXT NOT NULL,
	value   TEXT NOT NULL,
	PRIMARY KEY (user_id, name)
) STRICT;
`

// Errors about a request, rather than the database.
var (
	ErrNotFound    = errors.New("not found")
	ErrFull        = errors.New("the server isn't accepting new accounts")
	ErrTooMany     = errors.New("too many")
	ErrLastPasskey = errors.New("you can't remove your only passkey")
	ErrDenied      = errors.New("the login was denied")
)

// DB is a database. It's safe for concurrent use.
type DB struct {
	sql    *sql.DB
	tracer trace.Tracer
}

// Open opens a database file, creating it if needed.
func Open(ctx context.Context, name string) (*DB, error) {
	// SQLite would make the file readable by other users.
	f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	// Transactions lock the database when they start, as one that locks it later
	// fails if there was a write in between.
	params := url.Values{
		"_pragma": {"busy_timeout(10000)", "journal_mode(WAL)", "foreign_keys(1)"},
		"_txlock": {"immediate"},
	}
	conn, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Opaque: url.PathEscape(name), RawQuery: params.Encode()}).String())
	if err != nil {
		return nil, err
	}
	db := &DB{sql: conn, tracer: otel.Tracer("joelw.dev/planner/internal/db")}
	if err := db.migrate(ctx); err != nil {
		conn.Close()
		return nil, fmt.Errorf("opening %s: %w", name, err)
	}
	return db, nil
}

// Close closes the database.
func (db *DB) Close() error { return db.sql.Close() }

// Ping returns an error if the database can't be used.
func (db *DB) Ping(ctx context.Context) error { return db.sql.PingContext(ctx) }

func (db *DB) migrate(ctx context.Context) error {
	return db.tx(ctx, "migrate", func(ctx context.Context, tx *sql.Tx) error {
		var version int
		if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
			return err
		}
		var changes string
		switch version {
		case schemaVersion:
			return nil
		case 0:
			changes = schema
		case 1:
			return errors.New("the database is from a version that used SSH keys to log in, start with a new file")
		case 2:
			changes = invitesSchema + preferencesSchema
		case 3:
			changes = preferencesSchema
		default:
			return fmt.Errorf("the database has version %d, but this plannerd needs %d", version, schemaVersion)
		}
		_, err := tx.ExecContext(ctx, changes+fmt.Sprintf("PRAGMA user_version = %d", schemaVersion))
		return err
	})
}

// span runs f in a span for a database operation.
func (db *DB) span(ctx context.Context, name string, f func(context.Context) error) error {
	ctx, span := db.tracer.Start(ctx, "db "+name, trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	err := f(ctx)
	if err != nil && !expected(err) {
		span.RecordError(err)
		span.SetStatus(codes.Error, "")
	}
	return err
}

// expected reports whether an error is about the request, not the database.
func expected(err error) bool {
	for _, target := range []error{
		ErrNotFound, ErrFull, ErrTooMany, ErrLastPasskey, ErrDenied,
		syncer.ErrConflict, syncer.ErrUnknownCursor, context.Canceled,
	} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

func (db *DB) tx(ctx context.Context, name string, f func(context.Context, *sql.Tx) error) error {
	return db.span(ctx, name, func(ctx context.Context) error {
		tx, err := db.sql.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := f(ctx, tx); err != nil {
			return err
		}
		return tx.Commit()
	})
}

// Times have a fixed width, so that they sort as text.
func formatTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }
func now() string                   { return formatTime(time.Now()) }

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// Authenticate returns the user with a token, or ErrNotFound.
func (db *DB) Authenticate(ctx context.Context, token string) (userID string, err error) {
	err = db.span(ctx, "authenticate", func(ctx context.Context) error {
		var usedAt string
		err := db.sql.QueryRowContext(ctx, "SELECT user_id, used_at FROM tokens WHERE hash = ? AND used_at >= ?",
			hashToken(token), formatTime(time.Now().Add(-TokenLifetime))).Scan(&userID, &usedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		// Writing this on every request would be wasteful.
		if err != nil || usedAt > formatTime(time.Now().Add(-time.Hour)) {
			return err
		}
		_, err = db.sql.ExecContext(ctx, "UPDATE tokens SET used_at = ? WHERE hash = ?", now(), hashToken(token))
		return err
	})
	return userID, err
}

func insertSpace(ctx context.Context, tx *sql.Tx, userID, name string) (api.Space, error) {
	space := api.Space{ID: planner.NewID(), Name: name}
	if _, err := tx.ExecContext(ctx, "INSERT INTO spaces (id, name, created_at) VALUES (?, ?, ?)", space.ID, name, now()); err != nil {
		return api.Space{}, err
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO members (space_id, user_id, role) VALUES (?, ?, ?)", space.ID, userID, RoleOwner)
	return space, err
}

// Spaces returns the Spaces that a user has access to, starting with their own.
func (db *DB) Spaces(ctx context.Context, userID string) ([]api.Space, error) {
	spaces := []api.Space{}
	err := db.span(ctx, "list spaces", func(ctx context.Context) error {
		rows, err := db.sql.QueryContext(ctx, `
			SELECT s.id, s.name, iif(m.role = ?, '', u.name)
			FROM members m JOIN spaces s ON s.id = m.space_id
			JOIN members o ON o.space_id = s.id AND o.role = ? JOIN users u ON u.id = o.user_id
			WHERE m.user_id = ? ORDER BY m.role != ?, s.created_at, s.id`, RoleOwner, RoleOwner, userID, RoleOwner)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var space api.Space
			if err := rows.Scan(&space.ID, &space.Name, &space.Owner); err != nil {
				return err
			}
			spaces = append(spaces, space)
		}
		return rows.Err()
	})
	return spaces, err
}

// CreateSpace creates a space that a user owns.
func (db *DB) CreateSpace(ctx context.Context, userID, name string) (space api.Space, err error) {
	err = db.tx(ctx, "create space", func(ctx context.Context, tx *sql.Tx) error {
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM members WHERE user_id = ?", userID).Scan(&count); err != nil {
			return err
		}
		if count >= MaxSpaces {
			return fmt.Errorf("%w spaces", ErrTooMany)
		}
		space, err = insertSpace(ctx, tx, userID, name)
		return err
	})
	return space, err
}

// RenameSpace changes the name of a space.
func (db *DB) RenameSpace(ctx context.Context, spaceID, name string) error {
	return db.span(ctx, "rename space", func(ctx context.Context) error {
		_, err := db.sql.ExecContext(ctx, "UPDATE spaces SET name = ? WHERE id = ?", name, spaceID)
		return err
	})
}

// Role returns the Role of a user in a space, or ErrNotFound if they aren't a
// member or it doesn't exist.
func (db *DB) Role(ctx context.Context, spaceID, userID string) (role string, err error) {
	err = db.span(ctx, "get role", func(ctx context.Context) error {
		err := db.sql.QueryRowContext(ctx, "SELECT role FROM members WHERE space_id = ? AND user_id = ?", spaceID, userID).Scan(&role)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	return role, err
}

// Changes returns the items that changed after a cursor, or all items if it's
// empty. A cursor is the revision of the last change that was seen, or the ID of
// the space if there were none.
func (db *DB) Changes(ctx context.Context, spaceID, kind, cursor string) (syncer.Changes, error) {
	changes := syncer.Changes{Items: []syncer.Item{}, Deleted: []string{}, Cursor: cursor}
	if cursor == "" {
		changes.Cursor = spaceID
	}
	err := db.span(ctx, "list changes", func(ctx context.Context) error {
		var since int64
		if cursor != "" && cursor != spaceID {
			err := db.sql.QueryRowContext(ctx, "SELECT seq FROM history WHERE revision = ? AND space_id = ? AND kind = ?",
				cursor, spaceID, kind).Scan(&since)
			if errors.Is(err, sql.ErrNoRows) {
				return syncer.ErrUnknownCursor
			}
			if err != nil {
				return err
			}
		}
		rows, err := db.sql.QueryContext(ctx, `
			SELECT i.id, h.revision, h.text FROM items i JOIN history h ON h.seq = i.seq
			WHERE i.space_id = ? AND i.kind = ? AND i.seq > ? ORDER BY i.seq`, spaceID, kind, since)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, revision string
			var text sql.NullString
			if err := rows.Scan(&id, &revision, &text); err != nil {
				return err
			}
			if text.Valid {
				changes.Items = append(changes.Items, syncer.Item{ID: id, Revision: revision, Text: text.String})
			} else if cursor != "" {
				changes.Deleted = append(changes.Deleted, id)
			}
			changes.Cursor = revision
		}
		return rows.Err()
	})
	return changes, err
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// current returns an item, or ErrNotFound if it doesn't exist or was deleted.
func current(ctx context.Context, q querier, spaceID, kind, id string) (syncer.Item, error) {
	item := syncer.Item{ID: id}
	err := q.QueryRowContext(ctx, `
		SELECT h.revision, h.text FROM items i JOIN history h ON h.seq = i.seq
		WHERE i.space_id = ? AND i.kind = ? AND i.id = ? AND h.text IS NOT NULL`, spaceID, kind, id).Scan(&item.Revision, &item.Text)
	if errors.Is(err, sql.ErrNoRows) {
		return syncer.Item{}, ErrNotFound
	}
	return item, err
}

// Item returns an item, or ErrNotFound.
func (db *DB) Item(ctx context.Context, spaceID, kind, id string) (item syncer.Item, err error) {
	err = db.span(ctx, "get item", func(ctx context.Context) error {
		item, err = current(ctx, db.sql, spaceID, kind, id)
		return err
	})
	return item, err
}

// Write replaces the revision of an item, which is empty if it must not exist. A
// nil text deletes it. The limit is for the number of items of its kind.
func (db *DB) Write(ctx context.Context, userID, spaceID, kind, id, revision string, text *string, limit int) (syncer.Item, error) {
	item := syncer.Item{ID: id, Revision: rand.Text()}
	if text != nil {
		item.Text = *text
	}
	err := db.tx(ctx, "write item", func(ctx context.Context, tx *sql.Tx) error {
		old, err := current(ctx, tx, spaceID, kind, id)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if old.Revision != revision {
			return syncer.ErrConflict
		}
		if revision == "" {
			var count int
			if err := tx.QueryRowContext(ctx, `
				SELECT count(*) FROM items i JOIN history h ON h.seq = i.seq
				WHERE i.space_id = ? AND i.kind = ? AND h.text IS NOT NULL`, spaceID, kind).Scan(&count); err != nil {
				return err
			}
			if count >= limit {
				return fmt.Errorf("%w %s in the space", ErrTooMany, kind)
			}
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO history (revision, space_id, kind, item_id, text, user_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			item.Revision, spaceID, kind, id, text, userID, now())
		if err != nil {
			return err
		}
		seq, err := res.LastInsertId()
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO items (space_id, kind, id, seq) VALUES (?, ?, ?, ?)
			ON CONFLICT DO UPDATE SET seq = excluded.seq`, spaceID, kind, id, seq)
		return err
	})
	return item, err
}

// Backup copies the database to a new file, which is complete even if the server
// is running.
func Backup(ctx context.Context, database, name string) (err error) {
	if _, err := os.Stat(database); err != nil {
		return err
	}
	// VACUUM INTO accepts a file that is empty.
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(name)
		}
	}()
	if err := f.Close(); err != nil {
		return err
	}
	db, err := Open(ctx, database)
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.sql.ExecContext(ctx, "VACUUM INTO ?", name)
	return err
}
