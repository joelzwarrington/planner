package db

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"joelw.dev/planner/internal/planner"
)

const (
	SessionLifetime  = 30 * 24 * time.Hour
	RecoveryLifetime = 30 * time.Minute // to add a passkey after using a recovery code
	LoginLifetime    = 10 * time.Minute // to approve a computer
	verifiedLifetime = 5 * time.Minute  // before a passkey is needed again

	recoveryCodes = 10
	maxPasskeys   = 50
	maxLogins     = 10_000 // that wait for approval
)

// Passkey is a credential that can sign in to an account.
type Passkey struct {
	Name       string
	Credential webauthn.Credential
	CreatedAt  string
	UsedAt     string
}

// User is an account. It implements [webauthn.User].
type User struct {
	ID       string
	Name     string
	Passkeys []Passkey
}

func (u *User) WebAuthnID() []byte          { return []byte(u.ID) }
func (u *User) WebAuthnName() string        { return u.Name }
func (u *User) WebAuthnDisplayName() string { return u.Name }

func (u *User) WebAuthnCredentials() []webauthn.Credential {
	var credentials []webauthn.Credential
	for _, p := range u.Passkeys {
		credentials = append(credentials, p.Credential)
	}
	return credentials
}

// Descriptors identifies the passkeys of the user.
func (u *User) Descriptors() []protocol.CredentialDescriptor {
	return webauthn.Credentials(u.WebAuthnCredentials()).CredentialDescriptors()
}

// Session is a browser that's signed in.
type Session struct {
	hash       []byte
	UserID     string
	verifiedAt string // when a passkey was last used, or empty after a recovery code
}

// Restricted reports whether the session can only add a passkey.
func (s *Session) Restricted() bool { return s.verifiedAt == "" }

// Verified reports whether a passkey was used recently.
func (s *Session) Verified() bool {
	return s.verifiedAt > formatTime(time.Now().Add(-verifiedLifetime))
}

// Computer is a CLI that's logged in.
type Computer struct {
	ID, Name, CreatedAt, UsedAt string
}

// PendingLogin is a CLI that waits to be approved.
type PendingLogin struct {
	Code, Computer, Address string
}

// User returns a user with their passkeys, or ErrNotFound.
func (db *DB) User(ctx context.Context, userID string) (*User, error) {
	u := &User{ID: userID}
	err := db.span(ctx, "get user", func(ctx context.Context) error {
		err := db.sql.QueryRowContext(ctx, "SELECT name FROM users WHERE id = ?", userID).Scan(&u.Name)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		rows, err := db.sql.QueryContext(ctx, `
			SELECT name, credential, created_at, used_at FROM passkeys
			WHERE user_id = ? ORDER BY created_at, id`, userID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p Passkey
			var credential string
			if err := rows.Scan(&p.Name, &credential, &p.CreatedAt, &p.UsedAt); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(credential), &p.Credential); err != nil {
				return err
			}
			u.Passkeys = append(u.Passkeys, p)
		}
		return rows.Err()
	})
	return u, err
}

// checkUsers returns ErrFull if there can't be more users.
func checkUsers(ctx context.Context, q querier, limit int) error {
	var users int
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&users); err != nil {
		return err
	}
	if users >= limit {
		return ErrFull
	}
	return nil
}

// CheckUsers returns ErrFull if there can't be more users.
func (db *DB) CheckUsers(ctx context.Context, limit int) error {
	return db.span(ctx, "count users", func(ctx context.Context) error {
		return checkUsers(ctx, db.sql, limit)
	})
}

// CreateUser creates an account with its first passkey, and signs in to it.
func (db *DB) CreateUser(ctx context.Context, u *User, p Passkey, limit int) (token string, err error) {
	err = db.tx(ctx, "create user", func(ctx context.Context, tx *sql.Tx) error {
		if err := checkUsers(ctx, tx, limit); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO users (id, name, created_at) VALUES (?, ?, ?)", u.ID, u.Name, now()); err != nil {
			return err
		}
		if err := insertPasskey(ctx, tx, u.ID, p); err != nil {
			return err
		}
		if _, err := insertSpace(ctx, tx, u.ID, planner.DefaultSpace); err != nil {
			return err
		}
		token, err = insertSession(ctx, tx, u.ID, p.Credential.ID)
		return err
	})
	return token, err
}

func insertPasskey(ctx context.Context, tx *sql.Tx, userID string, p Passkey) error {
	credential, err := json.Marshal(p.Credential)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO passkeys (id, user_id, name, credential, created_at, used_at) VALUES (?, ?, ?, ?, ?, ?)",
		p.Credential.ID, userID, p.Name, string(credential), now(), now())
	return err
}

// updatePasskey saves a passkey after it was used.
func updatePasskey(ctx context.Context, tx *sql.Tx, userID string, c *webauthn.Credential) error {
	credential, err := json.Marshal(c)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "UPDATE passkeys SET credential = ?, used_at = ? WHERE id = ? AND user_id = ?",
		string(credential), now(), c.ID, userID)
	return changedOne(res, err)
}

// changedOne returns ErrNotFound if a statement didn't change anything.
func changedOne(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	return ErrNotFound
}

// insertSession creates a session and returns its token. Without a passkey, it's
// restricted.
func insertSession(ctx context.Context, tx *sql.Tx, userID string, passkeyID []byte) (token string, err error) {
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at < ?", now()); err != nil {
		return "", err
	}
	token = rand.Text()
	verifiedAt, lifetime := now(), SessionLifetime
	if passkeyID == nil {
		verifiedAt, lifetime = "", RecoveryLifetime
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO sessions (hash, user_id, passkey_id, verified_at, expires_at) VALUES (?, ?, ?, ?, ?)",
		hashToken(token), userID, passkeyID, verifiedAt, formatTime(time.Now().Add(lifetime)))
	return token, err
}

// SignIn creates a session for a user with the passkey that they used.
func (db *DB) SignIn(ctx context.Context, userID string, c *webauthn.Credential) (token string, err error) {
	err = db.tx(ctx, "sign in", func(ctx context.Context, tx *sql.Tx) error {
		if err := updatePasskey(ctx, tx, userID, c); err != nil {
			return err
		}
		token, err = insertSession(ctx, tx, userID, c.ID)
		return err
	})
	return token, err
}

// Session returns the Session with a token, or ErrNotFound.
func (db *DB) Session(ctx context.Context, token string) (*Session, error) {
	sess := &Session{hash: hashToken(token)}
	err := db.span(ctx, "get session", func(ctx context.Context) error {
		err := db.sql.QueryRowContext(ctx, "SELECT user_id, verified_at FROM sessions WHERE hash = ? AND expires_at > ?",
			sess.hash, now()).Scan(&sess.UserID, &sess.verifiedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	return sess, err
}

// Verify records that the user of a session used a passkey again.
func (db *DB) Verify(ctx context.Context, sess *Session, c *webauthn.Credential) error {
	return db.tx(ctx, "verify session", func(ctx context.Context, tx *sql.Tx) error {
		if err := updatePasskey(ctx, tx, sess.UserID, c); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "UPDATE sessions SET verified_at = ?, passkey_id = ? WHERE hash = ?", now(), c.ID, sess.hash)
		return changedOne(res, err)
	})
}

// SignOut deletes a session.
func (db *DB) SignOut(ctx context.Context, sess *Session) error {
	return db.span(ctx, "sign out", func(ctx context.Context) error {
		_, err := db.sql.ExecContext(ctx, "DELETE FROM sessions WHERE hash = ?", sess.hash)
		return err
	})
}

// AddPasskey adds a passkey to the user of a session, and replaces the session
// with one that isn't restricted.
func (db *DB) AddPasskey(ctx context.Context, sess *Session, p Passkey) (token string, err error) {
	err = db.tx(ctx, "add passkey", func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE hash = ?", sess.hash)
		if err := changedOne(res, err); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM passkeys WHERE user_id = ?", sess.UserID).Scan(&count); err != nil {
			return err
		}
		if count >= maxPasskeys {
			return fmt.Errorf("%w passkeys", ErrTooMany)
		}
		if err := insertPasskey(ctx, tx, sess.UserID, p); err != nil {
			return err
		}
		token, err = insertSession(ctx, tx, sess.UserID, p.Credential.ID)
		return err
	})
	return token, err
}

// RemovePasskey removes a passkey of a session's user, and signs out the other
// browsers that used it.
func (db *DB) RemovePasskey(ctx context.Context, sess *Session, id []byte) error {
	return db.tx(ctx, "remove passkey", func(ctx context.Context, tx *sql.Tx) error {
		var owned, count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FILTER (WHERE id = ?), count(*) FROM passkeys WHERE user_id = ?",
			id, sess.UserID).Scan(&owned, &count); err != nil {
			return err
		}
		if owned == 0 {
			return ErrNotFound
		}
		if count == 1 {
			return ErrLastPasskey
		}
		if _, err := tx.ExecContext(ctx, "UPDATE sessions SET passkey_id = NULL WHERE hash = ?", sess.hash); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE passkey_id = ?", id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM passkeys WHERE id = ?", id)
		return err
	})
}

// NewRecoveryCodes replaces the recovery codes of a user.
func (db *DB) NewRecoveryCodes(ctx context.Context, userID string) ([]string, error) {
	var codes []string
	err := db.tx(ctx, "create recovery codes", func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM recovery_codes WHERE user_id = ?", userID); err != nil {
			return err
		}
		for range recoveryCodes {
			code := newCode(16)
			if _, err := tx.ExecContext(ctx, "INSERT INTO recovery_codes (hash, user_id) VALUES (?, ?)", hashToken(code), userID); err != nil {
				return err
			}
			codes = append(codes, code)
		}
		return nil
	})
	return codes, err
}

// CountRecoveryCodes returns how many recovery codes a user has left.
func (db *DB) CountRecoveryCodes(ctx context.Context, userID string) (count int, err error) {
	err = db.span(ctx, "count recovery codes", func(ctx context.Context) error {
		return db.sql.QueryRowContext(ctx, "SELECT count(*) FROM recovery_codes WHERE user_id = ?", userID).Scan(&count)
	})
	return count, err
}

// Recover uses up a recovery code, and creates a restricted session for its user.
// It returns ErrNotFound if the code is wrong.
func (db *DB) Recover(ctx context.Context, code string) (token, userID string, err error) {
	err = db.tx(ctx, "use recovery code", func(ctx context.Context, tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "DELETE FROM recovery_codes WHERE hash = ? RETURNING user_id",
			hashToken(NormalizeCode(code))).Scan(&userID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		token, err = insertSession(ctx, tx, userID, nil)
		return err
	})
	return token, userID, err
}

// StartLogin creates a login for a CLI to poll with a secret, and for a user to
// find with a code.
func (db *DB) StartLogin(ctx context.Context, computer, address string) (secret, code string, err error) {
	secret, code = rand.Text(), newCode(8)
	err = db.tx(ctx, "start login", func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM cli_logins WHERE expires_at < ?", now()); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM cli_logins").Scan(&count); err != nil {
			return err
		}
		if count >= maxLogins {
			return fmt.Errorf("%w logins, try again later", ErrTooMany)
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO cli_logins (hash, code, computer, address, expires_at) VALUES (?, ?, ?, ?, ?)",
			hashToken(secret), code, computer, address, formatTime(time.Now().Add(LoginLifetime)))
		return err
	})
	return secret, code, err
}

// Login returns the Login with a code if it still waits for approval, or
// ErrNotFound.
func (db *DB) Login(ctx context.Context, code string) (l PendingLogin, err error) {
	err = db.span(ctx, "get login", func(ctx context.Context) error {
		err := db.sql.QueryRowContext(ctx, `
			SELECT code, computer, address FROM cli_logins
			WHERE code = ? AND user_id IS NULL AND NOT denied AND expires_at > ?`,
			NormalizeCode(code), now()).Scan(&l.Code, &l.Computer, &l.Address)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	return l, err
}

// DecideLogin approves a login for a user, or denies it. It returns ErrNotFound if
// it doesn't wait for approval.
func (db *DB) DecideLogin(ctx context.Context, code, userID string, approve bool) error {
	return db.span(ctx, "decide login", func(ctx context.Context) error {
		approvedBy := sql.NullString{String: userID, Valid: approve}
		res, err := db.sql.ExecContext(ctx, `
			UPDATE cli_logins SET user_id = ?, denied = ?
			WHERE code = ? AND user_id IS NULL AND NOT denied AND expires_at > ?`,
			approvedBy, !approve, NormalizeCode(code), now())
		return changedOne(res, err)
	})
}

// FinishLogin returns a token for the user who approved the login with a secret,
// which only works once. The token is empty if the login still waits for
// approval. If it doesn't exist or expired, it returns ErrNotFound.
func (db *DB) FinishLogin(ctx context.Context, secret string) (token, userID, account string, err error) {
	// This is polled, so don't lock the database until there's something to write.
	var decided bool
	err = db.span(ctx, "poll login", func(ctx context.Context) error {
		err := db.sql.QueryRowContext(ctx, "SELECT user_id IS NOT NULL OR denied FROM cli_logins WHERE hash = ? AND expires_at > ?",
			hashToken(secret), now()).Scan(&decided)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	if err != nil || !decided {
		return "", "", "", err
	}
	err = db.tx(ctx, "finish login", func(ctx context.Context, tx *sql.Tx) error {
		var approvedBy sql.NullString
		var name string
		err := tx.QueryRowContext(ctx, "DELETE FROM cli_logins WHERE hash = ? RETURNING user_id, computer",
			hashToken(secret)).Scan(&approvedBy, &name)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if !approvedBy.Valid {
			return nil // denied, which has to be committed
		}
		userID = approvedBy.String
		if err := tx.QueryRowContext(ctx, "SELECT name FROM users WHERE id = ?", userID).Scan(&account); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM tokens WHERE used_at < ?", formatTime(time.Now().Add(-TokenLifetime))); err != nil {
			return err
		}
		token = "pln_" + rand.Text()
		_, err = tx.ExecContext(ctx, "INSERT INTO tokens (hash, id, user_id, computer, created_at, used_at) VALUES (?, ?, ?, ?, ?, ?)",
			hashToken(token), rand.Text(), userID, name, now(), now())
		return err
	})
	if err == nil && token == "" {
		err = ErrDenied
	}
	return token, userID, account, err
}

// Computers returns the computers that a user is logged in on.
func (db *DB) Computers(ctx context.Context, userID string) ([]Computer, error) {
	var computers []Computer
	err := db.span(ctx, "list computers", func(ctx context.Context) error {
		rows, err := db.sql.QueryContext(ctx, `
			SELECT id, computer, created_at, used_at FROM tokens
			WHERE user_id = ? AND used_at >= ? ORDER BY created_at, id`, userID, formatTime(time.Now().Add(-TokenLifetime)))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c Computer
			if err := rows.Scan(&c.ID, &c.Name, &c.CreatedAt, &c.UsedAt); err != nil {
				return err
			}
			computers = append(computers, c)
		}
		return rows.Err()
	})
	return computers, err
}

// RemoveComputer logs out a computer of a user.
func (db *DB) RemoveComputer(ctx context.Context, userID, id string) error {
	return db.span(ctx, "remove computer", func(ctx context.Context) error {
		res, err := db.sql.ExecContext(ctx, "DELETE FROM tokens WHERE id = ? AND user_id = ?", id, userID)
		return changedOne(res, err)
	})
}

// RemoveToken makes a token stop working.
func (db *DB) RemoveToken(ctx context.Context, token string) error {
	return db.span(ctx, "remove token", func(ctx context.Context) error {
		_, err := db.sql.ExecContext(ctx, "DELETE FROM tokens WHERE hash = ?", hashToken(token))
		return err
	})
}

// Codes are typed by people, so they don't have vowels, which could spell words,
// or characters that look like others.
const codeAlphabet = "BCDFGHJKLMNPQRSTVWXZ23456789"

// newCode returns a random code with a dash after every 4 characters.
func newCode(length int) string {
	var b strings.Builder
	for i := range length {
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(codeAlphabet)))) // never fails
		b.WriteByte(codeAlphabet[n.Int64()])
	}
	return b.String()
}

// NormalizeCode formats a code that someone typed like newCode does.
func NormalizeCode(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range strings.ToUpper(s) {
		if !strings.ContainsRune(codeAlphabet, r) {
			continue
		}
		if n > 0 && n%4 == 0 {
			b.WriteByte('-')
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}
