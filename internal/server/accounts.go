package server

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
	sessionLifetime  = 30 * 24 * time.Hour
	recoveryLifetime = 30 * time.Minute // to add a passkey after using a recovery code
	loginLifetime    = 10 * time.Minute // to approve a computer
	verifiedLifetime = 5 * time.Minute  // before a passkey is needed again

	recoveryCodes = 10
	maxPasskeys   = 50
	maxLogins     = 10_000 // that wait for approval
)

// passkey is a credential that can sign in to an account.
type passkey struct {
	name       string
	credential webauthn.Credential
	createdAt  string
	usedAt     string
}

// user is an account. It implements [webauthn.User].
type user struct {
	id       string
	name     string
	passkeys []passkey
}

func (u *user) WebAuthnID() []byte          { return []byte(u.id) }
func (u *user) WebAuthnName() string        { return u.name }
func (u *user) WebAuthnDisplayName() string { return u.name }

func (u *user) WebAuthnCredentials() []webauthn.Credential {
	var credentials []webauthn.Credential
	for _, p := range u.passkeys {
		credentials = append(credentials, p.credential)
	}
	return credentials
}

func (u *user) descriptors() []protocol.CredentialDescriptor {
	return webauthn.Credentials(u.WebAuthnCredentials()).CredentialDescriptors()
}

// session is a browser that's signed in.
type session struct {
	hash       []byte
	userID     string
	verifiedAt string // when a passkey was last used, or empty after a recovery code
}

// restricted reports whether the session can only add a passkey.
func (s *session) restricted() bool { return s.verifiedAt == "" }

// verified reports whether a passkey was used recently.
func (s *session) verified() bool {
	return s.verifiedAt > formatTime(time.Now().Add(-verifiedLifetime))
}

// computer is a CLI that's logged in.
type computer struct {
	ID, Name, CreatedAt, UsedAt string
}

// pendingLogin is a CLI that waits to be approved.
type pendingLogin struct {
	Code, Computer, Address string
}

func (s *store) user(ctx context.Context, userID string) (*user, error) {
	u := &user{id: userID}
	err := s.span(ctx, "get user", func(ctx context.Context) error {
		err := s.db.QueryRowContext(ctx, "SELECT name FROM users WHERE id = ?", userID).Scan(&u.name)
		if errors.Is(err, sql.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		rows, err := s.db.QueryContext(ctx, `
			SELECT name, credential, created_at, used_at FROM passkeys
			WHERE user_id = ? ORDER BY created_at, id`, userID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p passkey
			var credential string
			if err := rows.Scan(&p.name, &credential, &p.createdAt, &p.usedAt); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(credential), &p.credential); err != nil {
				return err
			}
			u.passkeys = append(u.passkeys, p)
		}
		return rows.Err()
	})
	return u, err
}

// checkUsers returns errFull if there can't be more users.
func checkUsers(ctx context.Context, q querier, limit int) error {
	var users int
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&users); err != nil {
		return err
	}
	if users >= limit {
		return errFull
	}
	return nil
}

// createUser creates an account with its first passkey, and signs in to it.
func (s *store) createUser(ctx context.Context, u *user, p passkey, limit int) (token string, err error) {
	err = s.tx(ctx, "create user", func(ctx context.Context, tx *sql.Tx) error {
		if err := checkUsers(ctx, tx, limit); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO users (id, name, created_at) VALUES (?, ?, ?)", u.id, u.name, now()); err != nil {
			return err
		}
		if err := insertPasskey(ctx, tx, u.id, p); err != nil {
			return err
		}
		if _, err := insertSpace(ctx, tx, u.id, planner.DefaultSpace); err != nil {
			return err
		}
		token, err = insertSession(ctx, tx, u.id, p.credential.ID)
		return err
	})
	return token, err
}

func insertPasskey(ctx context.Context, tx *sql.Tx, userID string, p passkey) error {
	credential, err := json.Marshal(p.credential)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO passkeys (id, user_id, name, credential, created_at, used_at) VALUES (?, ?, ?, ?, ?, ?)",
		p.credential.ID, userID, p.name, string(credential), now(), now())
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

// changedOne returns errNotFound if a statement didn't change anything.
func changedOne(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	return errNotFound
}

// insertSession creates a session and returns its token. Without a passkey, it's
// restricted.
func insertSession(ctx context.Context, tx *sql.Tx, userID string, passkeyID []byte) (token string, err error) {
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at < ?", now()); err != nil {
		return "", err
	}
	token = rand.Text()
	verifiedAt, lifetime := now(), sessionLifetime
	if passkeyID == nil {
		verifiedAt, lifetime = "", recoveryLifetime
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO sessions (hash, user_id, passkey_id, verified_at, expires_at) VALUES (?, ?, ?, ?, ?)",
		hashToken(token), userID, passkeyID, verifiedAt, formatTime(time.Now().Add(lifetime)))
	return token, err
}

// signIn creates a session for a user with the passkey that they used.
func (s *store) signIn(ctx context.Context, userID string, c *webauthn.Credential) (token string, err error) {
	err = s.tx(ctx, "sign in", func(ctx context.Context, tx *sql.Tx) error {
		if err := updatePasskey(ctx, tx, userID, c); err != nil {
			return err
		}
		token, err = insertSession(ctx, tx, userID, c.ID)
		return err
	})
	return token, err
}

// session returns the session with a token, or errNotFound.
func (s *store) session(ctx context.Context, token string) (*session, error) {
	sess := &session{hash: hashToken(token)}
	err := s.span(ctx, "get session", func(ctx context.Context) error {
		err := s.db.QueryRowContext(ctx, "SELECT user_id, verified_at FROM sessions WHERE hash = ? AND expires_at > ?",
			sess.hash, now()).Scan(&sess.userID, &sess.verifiedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return errNotFound
		}
		return err
	})
	return sess, err
}

// verify records that the user of a session used a passkey again.
func (s *store) verify(ctx context.Context, sess *session, c *webauthn.Credential) error {
	return s.tx(ctx, "verify session", func(ctx context.Context, tx *sql.Tx) error {
		if err := updatePasskey(ctx, tx, sess.userID, c); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "UPDATE sessions SET verified_at = ?, passkey_id = ? WHERE hash = ?", now(), c.ID, sess.hash)
		return changedOne(res, err)
	})
}

func (s *store) signOut(ctx context.Context, sess *session) error {
	return s.span(ctx, "sign out", func(ctx context.Context) error {
		_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE hash = ?", sess.hash)
		return err
	})
}

// addPasskey adds a passkey to the user of a session, and replaces the session
// with one that isn't restricted.
func (s *store) addPasskey(ctx context.Context, sess *session, p passkey) (token string, err error) {
	err = s.tx(ctx, "add passkey", func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE hash = ?", sess.hash)
		if err := changedOne(res, err); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM passkeys WHERE user_id = ?", sess.userID).Scan(&count); err != nil {
			return err
		}
		if count >= maxPasskeys {
			return fmt.Errorf("%w passkeys", errTooMany)
		}
		if err := insertPasskey(ctx, tx, sess.userID, p); err != nil {
			return err
		}
		token, err = insertSession(ctx, tx, sess.userID, p.credential.ID)
		return err
	})
	return token, err
}

// removePasskey removes a passkey of a session's user, and signs out the other
// browsers that used it.
func (s *store) removePasskey(ctx context.Context, sess *session, id []byte) error {
	return s.tx(ctx, "remove passkey", func(ctx context.Context, tx *sql.Tx) error {
		var owned, count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FILTER (WHERE id = ?), count(*) FROM passkeys WHERE user_id = ?",
			id, sess.userID).Scan(&owned, &count); err != nil {
			return err
		}
		if owned == 0 {
			return errNotFound
		}
		if count == 1 {
			return errLastPasskey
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

// newRecoveryCodes replaces the recovery codes of a user.
func (s *store) newRecoveryCodes(ctx context.Context, userID string) ([]string, error) {
	var codes []string
	err := s.tx(ctx, "create recovery codes", func(ctx context.Context, tx *sql.Tx) error {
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

func (s *store) countRecoveryCodes(ctx context.Context, userID string) (count int, err error) {
	err = s.span(ctx, "count recovery codes", func(ctx context.Context) error {
		return s.db.QueryRowContext(ctx, "SELECT count(*) FROM recovery_codes WHERE user_id = ?", userID).Scan(&count)
	})
	return count, err
}

// recover uses up a recovery code, and creates a restricted session for its user.
// It returns errNotFound if the code is wrong.
func (s *store) recover(ctx context.Context, code string) (token, userID string, err error) {
	err = s.tx(ctx, "use recovery code", func(ctx context.Context, tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "DELETE FROM recovery_codes WHERE hash = ? RETURNING user_id",
			hashToken(normalizeCode(code))).Scan(&userID)
		if errors.Is(err, sql.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		token, err = insertSession(ctx, tx, userID, nil)
		return err
	})
	return token, userID, err
}

// startLogin creates a login for a CLI to poll with a secret, and for a user to
// find with a code.
func (s *store) startLogin(ctx context.Context, computer, address string) (secret, code string, err error) {
	secret, code = rand.Text(), newCode(8)
	err = s.tx(ctx, "start login", func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM cli_logins WHERE expires_at < ?", now()); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM cli_logins").Scan(&count); err != nil {
			return err
		}
		if count >= maxLogins {
			return fmt.Errorf("%w logins, try again later", errTooMany)
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO cli_logins (hash, code, computer, address, expires_at) VALUES (?, ?, ?, ?, ?)",
			hashToken(secret), code, computer, address, formatTime(time.Now().Add(loginLifetime)))
		return err
	})
	return secret, code, err
}

// login returns the login with a code if it still waits for approval, or
// errNotFound.
func (s *store) login(ctx context.Context, code string) (l pendingLogin, err error) {
	err = s.span(ctx, "get login", func(ctx context.Context) error {
		err := s.db.QueryRowContext(ctx, `
			SELECT code, computer, address FROM cli_logins
			WHERE code = ? AND user_id IS NULL AND NOT denied AND expires_at > ?`,
			normalizeCode(code), now()).Scan(&l.Code, &l.Computer, &l.Address)
		if errors.Is(err, sql.ErrNoRows) {
			return errNotFound
		}
		return err
	})
	return l, err
}

// decideLogin approves a login for a user, or denies it. It returns errNotFound if
// it doesn't wait for approval.
func (s *store) decideLogin(ctx context.Context, code, userID string, approve bool) error {
	return s.span(ctx, "decide login", func(ctx context.Context) error {
		approvedBy := sql.NullString{String: userID, Valid: approve}
		res, err := s.db.ExecContext(ctx, `
			UPDATE cli_logins SET user_id = ?, denied = ?
			WHERE code = ? AND user_id IS NULL AND NOT denied AND expires_at > ?`,
			approvedBy, !approve, normalizeCode(code), now())
		return changedOne(res, err)
	})
}

// finishLogin returns a token for the user who approved the login with a secret,
// which only works once. The token is empty if the login still waits for
// approval. If it doesn't exist or expired, it returns errNotFound.
func (s *store) finishLogin(ctx context.Context, secret string) (token, userID, account string, err error) {
	// This is polled, so don't lock the database until there's something to write.
	var decided bool
	err = s.span(ctx, "poll login", func(ctx context.Context) error {
		err := s.db.QueryRowContext(ctx, "SELECT user_id IS NOT NULL OR denied FROM cli_logins WHERE hash = ? AND expires_at > ?",
			hashToken(secret), now()).Scan(&decided)
		if errors.Is(err, sql.ErrNoRows) {
			return errNotFound
		}
		return err
	})
	if err != nil || !decided {
		return "", "", "", err
	}
	err = s.tx(ctx, "finish login", func(ctx context.Context, tx *sql.Tx) error {
		var approvedBy sql.NullString
		var name string
		err := tx.QueryRowContext(ctx, "DELETE FROM cli_logins WHERE hash = ? RETURNING user_id, computer",
			hashToken(secret)).Scan(&approvedBy, &name)
		if errors.Is(err, sql.ErrNoRows) {
			return errNotFound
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
		if _, err := tx.ExecContext(ctx, "DELETE FROM tokens WHERE used_at < ?", formatTime(time.Now().Add(-tokenLifetime))); err != nil {
			return err
		}
		token = "pln_" + rand.Text()
		_, err = tx.ExecContext(ctx, "INSERT INTO tokens (hash, id, user_id, computer, created_at, used_at) VALUES (?, ?, ?, ?, ?, ?)",
			hashToken(token), rand.Text(), userID, name, now(), now())
		return err
	})
	if err == nil && token == "" {
		err = errDenied
	}
	return token, userID, account, err
}

func (s *store) computers(ctx context.Context, userID string) ([]computer, error) {
	var computers []computer
	err := s.span(ctx, "list computers", func(ctx context.Context) error {
		rows, err := s.db.QueryContext(ctx, `
			SELECT id, computer, created_at, used_at FROM tokens
			WHERE user_id = ? AND used_at >= ? ORDER BY created_at, id`, userID, formatTime(time.Now().Add(-tokenLifetime)))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c computer
			if err := rows.Scan(&c.ID, &c.Name, &c.CreatedAt, &c.UsedAt); err != nil {
				return err
			}
			computers = append(computers, c)
		}
		return rows.Err()
	})
	return computers, err
}

func (s *store) removeComputer(ctx context.Context, userID, id string) error {
	return s.span(ctx, "remove computer", func(ctx context.Context) error {
		res, err := s.db.ExecContext(ctx, "DELETE FROM tokens WHERE id = ? AND user_id = ?", id, userID)
		return changedOne(res, err)
	})
}

func (s *store) removeToken(ctx context.Context, token string) error {
	return s.span(ctx, "remove token", func(ctx context.Context) error {
		_, err := s.db.ExecContext(ctx, "DELETE FROM tokens WHERE hash = ?", hashToken(token))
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

// normalizeCode formats a code that someone typed like newCode does.
func normalizeCode(s string) string {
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
