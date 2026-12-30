package db

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"
)

func open(t *testing.T, name string) *DB {
	t.Helper()
	db, err := Open(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func exec(t *testing.T, db *DB, query string) {
	t.Helper()
	if _, err := db.sql.ExecContext(t.Context(), query); err != nil {
		t.Fatal(err)
	}
}

// A database that isn't usable anymore must be left alone.
func TestOldDatabase(t *testing.T) {
	name := filepath.Join(t.TempDir(), "old.db")
	exec(t, open(t, name), "PRAGMA user_version = 1")
	if _, err := Open(t.Context(), name); err == nil || !strings.Contains(err.Error(), "start with a new file") {
		t.Errorf("got error %v", err)
	}
}

// Databases from older versions keep what they have.
func TestUpgradeDatabase(t *testing.T) {
	for version, downgrade := range map[int]string{
		2: "DROP TABLE invites; DROP TABLE preferences; PRAGMA user_version = 2",
		3: "DROP TABLE preferences; PRAGMA user_version = 3",
	} {
		t.Run(fmt.Sprintf("version %d", version), func(t *testing.T) {
			name := filepath.Join(t.TempDir(), "old.db")
			db := open(t, name)
			p := Passkey{Name: "laptop", Credential: webauthn.Credential{ID: []byte("a")}}
			if _, err := db.CreateUser(t.Context(), &User{ID: "alice", Name: "alice"}, p, 10); err != nil {
				t.Fatal(err)
			}
			exec(t, db, downgrade)

			db = open(t, name)
			spaces, err := db.Spaces(t.Context(), "alice")
			if err != nil || len(spaces) != 1 {
				t.Fatalf("got spaces %+v, %v", spaces, err)
			}
			if _, _, err := db.CreateInvite(t.Context(), spaces[0].ID); err != nil {
				t.Error(err)
			}
			if err := db.SetPreference(t.Context(), "alice", "theme", "vivid"); err != nil {
				t.Error(err)
			}
			var version int
			if err := db.sql.QueryRowContext(t.Context(), "PRAGMA user_version").Scan(&version); err != nil || version != schemaVersion {
				t.Errorf("got version %d, %v", version, err)
			}
		})
	}
}

func TestPreferences(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "planner.db"))
	for i, name := range []string{"alice", "bob"} {
		p := Passkey{Credential: webauthn.Credential{ID: []byte{byte(i)}}}
		if _, err := db.CreateUser(t.Context(), &User{ID: name, Name: name}, p, 10); err != nil {
			t.Fatal(err)
		}
	}
	want := func(userID, want string) {
		t.Helper()
		if got, err := db.Preference(t.Context(), userID, "theme"); err != nil || got != want {
			t.Errorf("%s: got %q, %v, want %q", userID, got, err, want)
		}
	}
	want("alice", "")
	for _, value := range []string{"vivid", "mono"} {
		if err := db.SetPreference(t.Context(), "alice", "theme", value); err != nil {
			t.Fatal(err)
		}
		want("alice", value)
	}
	want("bob", "")
}
