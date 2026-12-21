package server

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
	"joelw.dev/planner/syncer"
)

// Tokens stop working when they haven't been used for this long.
const tokenLifetime = 90 * 24 * time.Hour

const roleOwner = "owner"

// The version of the schema, held in the database's user_version.
const schemaVersion = 1

// Items belong to a space, and members give users access to it. The history has
// every version of every item, including the current one. A version that deleted
// the item has no text.
const schema = `
CREATE TABLE users (
	id         TEXT PRIMARY KEY,
	created_at TEXT NOT NULL
) STRICT;

CREATE TABLE keys (
	fingerprint TEXT PRIMARY KEY,
	user_id     TEXT NOT NULL REFERENCES users (id),
	public_key  TEXT NOT NULL,
	created_at  TEXT NOT NULL
) STRICT;
CREATE INDEX keys_user ON keys (user_id);

CREATE TABLE tokens (
	hash        BLOB PRIMARY KEY,
	user_id     TEXT NOT NULL REFERENCES users (id),
	fingerprint TEXT NOT NULL REFERENCES keys (fingerprint),
	created_at  TEXT NOT NULL,
	used_at     TEXT NOT NULL
) STRICT;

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
`

var (
	errNotFound   = errors.New("not found")
	errKeyInUse   = errors.New("the key belongs to another account")
	errSignupCode = errors.New("the server needs a signup code to create an account")
	errFull       = errors.New("the server isn't accepting new accounts")
	errTooMany    = errors.New("too many")
)

type store struct {
	db     *sql.DB
	tracer trace.Tracer
}

func openStore(ctx context.Context, name string) (*store, error) {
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
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Opaque: url.PathEscape(name), RawQuery: params.Encode()}).String())
	if err != nil {
		return nil, err
	}
	s := &store{db: db, tracer: otel.Tracer(scope)}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("opening %s: %w", name, err)
	}
	return s, nil
}

func (s *store) migrate(ctx context.Context) error {
	return s.tx(ctx, "migrate", func(ctx context.Context, tx *sql.Tx) error {
		var version int
		if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
			return err
		}
		switch version {
		case schemaVersion:
			return nil
		case 0:
			_, err := tx.ExecContext(ctx, schema+fmt.Sprintf("PRAGMA user_version = %d", schemaVersion))
			return err
		}
		return fmt.Errorf("the database has version %d, but this plannerd needs %d", version, schemaVersion)
	})
}

// span runs f in a span for a database operation.
func (s *store) span(ctx context.Context, name string, f func(context.Context) error) error {
	ctx, span := s.tracer.Start(ctx, "db "+name, trace.WithSpanKind(trace.SpanKindClient))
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
		errNotFound, errKeyInUse, errSignupCode, errFull, errTooMany,
		syncer.ErrConflict, syncer.ErrUnknownCursor, context.Canceled,
	} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

func (s *store) tx(ctx context.Context, name string, f func(context.Context, *sql.Tx) error) error {
	return s.span(ctx, name, func(ctx context.Context) error {
		tx, err := s.db.BeginTx(ctx, nil)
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

// login returns a new token for the user with a key. If there isn't one, it
// creates them, unless allow returns an error given the number of users.
func (s *store) login(ctx context.Context, key api.Key, allow func(users int) error) (login api.Login, userID string, err error) {
	login.Token = "pln_" + rand.Text()
	err = s.tx(ctx, "login", func(ctx context.Context, tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "SELECT user_id FROM keys WHERE fingerprint = ?", key.Fingerprint).Scan(&userID)
		if errors.Is(err, sql.ErrNoRows) {
			var users int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&users); err != nil {
				return err
			}
			if err := allow(users); err != nil {
				return err
			}
			login.Created = true
			userID = rand.Text()
			if _, err := tx.ExecContext(ctx, "INSERT INTO users (id, created_at) VALUES (?, ?)", userID, now()); err != nil {
				return err
			}
			if err := insertKey(ctx, tx, userID, key); err != nil {
				return err
			}
			_, err = insertSpace(ctx, tx, userID, planner.DefaultSpace)
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM tokens WHERE used_at < ?", formatTime(time.Now().Add(-tokenLifetime))); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO tokens (hash, user_id, fingerprint, created_at, used_at) VALUES (?, ?, ?, ?, ?)",
			hashToken(login.Token), userID, key.Fingerprint, now(), now())
		return err
	})
	return login, userID, err
}

// authenticate returns the user with a token, or errNotFound.
func (s *store) authenticate(ctx context.Context, token string) (userID string, err error) {
	err = s.span(ctx, "authenticate", func(ctx context.Context) error {
		var usedAt string
		err := s.db.QueryRowContext(ctx, "SELECT user_id, used_at FROM tokens WHERE hash = ? AND used_at >= ?",
			hashToken(token), formatTime(time.Now().Add(-tokenLifetime))).Scan(&userID, &usedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return errNotFound
		}
		// Writing this on every request would be wasteful.
		if err != nil || usedAt > formatTime(time.Now().Add(-time.Hour)) {
			return err
		}
		_, err = s.db.ExecContext(ctx, "UPDATE tokens SET used_at = ? WHERE hash = ?", now(), hashToken(token))
		return err
	})
	return userID, err
}

func insertKey(ctx context.Context, tx *sql.Tx, userID string, key api.Key) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO keys (fingerprint, user_id, public_key, created_at) VALUES (?, ?, ?, ?)",
		key.Fingerprint, userID, key.PublicKey, key.CreatedAt)
	return err
}

func (s *store) keys(ctx context.Context, userID string) ([]api.Key, error) {
	keys := []api.Key{}
	err := s.span(ctx, "list keys", func(ctx context.Context) error {
		rows, err := s.db.QueryContext(ctx, "SELECT fingerprint, public_key, created_at FROM keys WHERE user_id = ? ORDER BY created_at", userID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k api.Key
			if err := rows.Scan(&k.Fingerprint, &k.PublicKey, &k.CreatedAt); err != nil {
				return err
			}
			keys = append(keys, k)
		}
		return rows.Err()
	})
	return keys, err
}

// addKey adds a key to a user. It does nothing if they already have it.
func (s *store) addKey(ctx context.Context, userID string, key api.Key, limit int) error {
	return s.tx(ctx, "add key", func(ctx context.Context, tx *sql.Tx) error {
		var owner string
		err := tx.QueryRowContext(ctx, "SELECT user_id FROM keys WHERE fingerprint = ?", key.Fingerprint).Scan(&owner)
		switch {
		case err == nil && owner == userID:
			return nil
		case err == nil:
			return errKeyInUse
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM keys WHERE user_id = ?", userID).Scan(&count); err != nil {
			return err
		}
		if count >= limit {
			return fmt.Errorf("%w keys", errTooMany)
		}
		return insertKey(ctx, tx, userID, key)
	})
}

func insertSpace(ctx context.Context, tx *sql.Tx, userID, name string) (api.Space, error) {
	space := api.Space{ID: rand.Text(), Name: name}
	if _, err := tx.ExecContext(ctx, "INSERT INTO spaces (id, name, created_at) VALUES (?, ?, ?)", space.ID, name, now()); err != nil {
		return api.Space{}, err
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO members (space_id, user_id, role) VALUES (?, ?, ?)", space.ID, userID, roleOwner)
	return space, err
}

func (s *store) spaces(ctx context.Context, userID string) ([]api.Space, error) {
	spaces := []api.Space{}
	err := s.span(ctx, "list spaces", func(ctx context.Context) error {
		rows, err := s.db.QueryContext(ctx, `
			SELECT s.id, s.name FROM spaces s JOIN members m ON m.space_id = s.id
			WHERE m.user_id = ? ORDER BY s.created_at, s.id`, userID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var space api.Space
			if err := rows.Scan(&space.ID, &space.Name); err != nil {
				return err
			}
			spaces = append(spaces, space)
		}
		return rows.Err()
	})
	return spaces, err
}

func (s *store) createSpace(ctx context.Context, userID, name string, limit int) (space api.Space, err error) {
	err = s.tx(ctx, "create space", func(ctx context.Context, tx *sql.Tx) error {
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM members WHERE user_id = ?", userID).Scan(&count); err != nil {
			return err
		}
		if count >= limit {
			return fmt.Errorf("%w spaces", errTooMany)
		}
		space, err = insertSpace(ctx, tx, userID, name)
		return err
	})
	return space, err
}

func (s *store) renameSpace(ctx context.Context, spaceID, name string) error {
	return s.span(ctx, "rename space", func(ctx context.Context) error {
		_, err := s.db.ExecContext(ctx, "UPDATE spaces SET name = ? WHERE id = ?", name, spaceID)
		return err
	})
}

// role returns the role of a user in a space, or errNotFound if they aren't a
// member or it doesn't exist.
func (s *store) role(ctx context.Context, spaceID, userID string) (role string, err error) {
	err = s.span(ctx, "get role", func(ctx context.Context) error {
		err := s.db.QueryRowContext(ctx, "SELECT role FROM members WHERE space_id = ? AND user_id = ?", spaceID, userID).Scan(&role)
		if errors.Is(err, sql.ErrNoRows) {
			return errNotFound
		}
		return err
	})
	return role, err
}

// changes returns the items that changed after a cursor, or all items if it's
// empty. A cursor is the revision of the last change that was seen, or the ID of
// the space if there were none.
func (s *store) changes(ctx context.Context, spaceID, kind, cursor string) (syncer.Changes, error) {
	changes := syncer.Changes{Items: []syncer.Item{}, Deleted: []string{}, Cursor: cursor}
	if cursor == "" {
		changes.Cursor = spaceID
	}
	err := s.span(ctx, "list changes", func(ctx context.Context) error {
		var since int64
		if cursor != "" && cursor != spaceID {
			err := s.db.QueryRowContext(ctx, "SELECT seq FROM history WHERE revision = ? AND space_id = ? AND kind = ?",
				cursor, spaceID, kind).Scan(&since)
			if errors.Is(err, sql.ErrNoRows) {
				return syncer.ErrUnknownCursor
			}
			if err != nil {
				return err
			}
		}
		rows, err := s.db.QueryContext(ctx, `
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

// current returns an item, or errNotFound if it doesn't exist or was deleted.
func current(ctx context.Context, q querier, spaceID, kind, id string) (syncer.Item, error) {
	item := syncer.Item{ID: id}
	err := q.QueryRowContext(ctx, `
		SELECT h.revision, h.text FROM items i JOIN history h ON h.seq = i.seq
		WHERE i.space_id = ? AND i.kind = ? AND i.id = ? AND h.text IS NOT NULL`, spaceID, kind, id).Scan(&item.Revision, &item.Text)
	if errors.Is(err, sql.ErrNoRows) {
		return syncer.Item{}, errNotFound
	}
	return item, err
}

func (s *store) item(ctx context.Context, spaceID, kind, id string) (item syncer.Item, err error) {
	err = s.span(ctx, "get item", func(ctx context.Context) error {
		item, err = current(ctx, s.db, spaceID, kind, id)
		return err
	})
	return item, err
}

// write replaces the revision of an item, which is empty if it must not exist. A
// nil text deletes it. The limit is for the number of items of its kind.
func (s *store) write(ctx context.Context, userID, spaceID, kind, id, revision string, text *string, limit int) (syncer.Item, error) {
	item := syncer.Item{ID: id, Revision: rand.Text()}
	if text != nil {
		item.Text = *text
	}
	err := s.tx(ctx, "write item", func(ctx context.Context, tx *sql.Tx) error {
		old, err := current(ctx, tx, spaceID, kind, id)
		if err != nil && !errors.Is(err, errNotFound) {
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
				return fmt.Errorf("%w %s in the space", errTooMany, kind)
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
	s, err := openStore(ctx, database)
	if err != nil {
		return err
	}
	defer s.db.Close()
	_, err = s.db.ExecContext(ctx, "VACUUM INTO ?", name)
	return err
}
