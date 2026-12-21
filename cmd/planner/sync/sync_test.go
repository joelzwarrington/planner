package sync

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"charm.land/log/v2"
	"github.com/spf13/cobra"

	"joelw.dev/planner/internal/server"
)

// computer has its own home directory, and one for tasks and events.
type computer struct {
	home, dir string
}

func newComputer(t *testing.T) computer {
	t.Helper()
	c := computer{t.TempDir(), t.TempDir()}
	if err := os.Mkdir(filepath.Join(c.home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(c.home, ".ssh", "id_ed25519")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	c.write(t, "", "")
	return c
}

func (c computer) write(t *testing.T, tasks, events string) {
	t.Helper()
	for name, content := range map[string]string{"todo.txt": tasks, "calendar.txt": events} {
		if err := os.WriteFile(filepath.Join(c.dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func (c computer) read(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(c.dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// lines returns the lines of a file, sorted and without IDs.
func (c computer) lines(t *testing.T, name string) string {
	t.Helper()
	var lines []string
	for line := range strings.Lines(c.read(t, name)) {
		words := slices.DeleteFunc(strings.Fields(line), func(w string) bool { return strings.HasPrefix(w, "id:") })
		lines = append(lines, strings.Join(words, " "))
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

func (c computer) try(t *testing.T, args ...string) (stdout, logs string, err error) {
	t.Helper()
	t.Setenv("HOME", c.home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("SSH_AUTH_SOCK", "")
	t.Chdir(c.dir)
	var out, logged bytes.Buffer
	cmd := &cobra.Command{Use: "planner", SilenceUsage: true, SilenceErrors: true}
	cmd.AddCommand(NewCommand())
	cmd.SetArgs(args)
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	err = cmd.ExecuteContext(log.WithContext(t.Context(), log.New(&logged)))
	return out.String(), logged.String(), err
}

func (c computer) run(t *testing.T, args ...string) (logs string) {
	t.Helper()
	_, logs, err := c.try(t, args...)
	if err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	return logs
}

func startServer(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip(err)
	}
	var handler http.Handler
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	s, err := server.New(t.Context(), server.Config{
		Database: filepath.Join(t.TempDir(), "plannerd.db"),
		URL:      ts.URL,
		MaxUsers: 10,
		Logger:   slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	handler = s
	t.Cleanup(func() {
		ts.Close()
		s.Close()
	})
	return ts.URL
}

func equal(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s:\ngot:\n%s\nwant:\n%s", what, got, want)
	}
}

func TestSync(t *testing.T) {
	url := startServer(t)
	desktop, laptop := newComputer(t), newComputer(t)

	const (
		tasks  = "(A) 2026-12-01 Email @bob about +Launch plans\nCall Mom\nCall Mom\n"
		events = "2026-12-25 Christmas\n2027-01-05 10:30 Team sync every:tue id:sync\n2027-01-13 14:00 Team sync id:sync replaces:2027-01-12\n"
	)
	desktop.write(t, tasks, events)
	if logs := desktop.run(t, "sync", "login", url); !strings.Contains(logs, "created a new account") {
		t.Errorf("got logs %s", logs)
	}
	equal(t, "tasks before syncing", desktop.read(t, "todo.txt"), tasks)

	// The laptop has the same key, and so the same account.
	if err := os.CopyFS(filepath.Join(laptop.home, ".ssh2"), os.DirFS(filepath.Join(desktop.home, ".ssh"))); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(laptop.home, ".ssh2", "id_ed25519")
	if err := os.Chmod(key, 0o600); err != nil {
		t.Fatal(err)
	}
	if logs := laptop.run(t, "sync", "login", url, "--key", key); !strings.Contains(logs, "existing account") {
		t.Errorf("got logs %s", logs)
	}
	if _, _, err := desktop.try(t, "sync"); err == nil || !strings.Contains(err.Error(), "planner sync link") {
		t.Errorf("syncing without a link: got error %v", err)
	}
	desktop.run(t, "sync", "link")
	laptop.run(t, "sync", "link", "personal")

	// A dry run changes nothing.
	if logs := desktop.run(t, "sync", "-n"); !strings.Contains(logs, "Christmas") || strings.Contains(logs, "id:") {
		t.Errorf("got logs %s", logs)
	}
	equal(t, "tasks after a dry run", desktop.read(t, "todo.txt"), tasks)

	desktop.run(t, "sync")
	laptop.run(t, "sync")
	equal(t, "tasks", laptop.read(t, "todo.txt"), desktop.read(t, "todo.txt"))
	equal(t, "events", laptop.read(t, "calendar.txt"), desktop.read(t, "calendar.txt"))
	if n := strings.Count(desktop.read(t, "todo.txt"), " id:"); n != 3 {
		t.Errorf("%d tasks have an ID", n)
	}
	if logs := desktop.run(t, "sync"); !strings.Contains(logs, "changes=0") {
		t.Errorf("syncing again: got logs %s", logs)
	}

	// Change one task on both, delete another on one, and add to both.
	edit := func(c computer, old, new string) {
		c.write(t, strings.Replace(c.read(t, "todo.txt"), old, new, 1), c.read(t, "calendar.txt"))
	}
	edit(desktop, "(A)", "(B)")
	edit(laptop, "(A)", "(C)")
	lines := strings.SplitAfter(laptop.read(t, "todo.txt"), "\n")
	laptop.write(t, lines[0]+lines[2]+"Buy milk\n", strings.Replace(laptop.read(t, "calendar.txt"), "14:00", "15:00", 1))
	desktop.run(t, "sync")
	if logs := laptop.run(t, "sync"); !strings.Contains(logs, "keeping both") {
		t.Errorf("got logs %s", logs)
	}
	desktop.run(t, "sync")
	want := "(B) 2026-12-01 Email @bob about +Launch plans\n(C) 2026-12-01 Email @bob about +Launch plans\nBuy milk\nCall Mom"
	equal(t, "desktop tasks", desktop.lines(t, "todo.txt"), want)
	equal(t, "laptop tasks", laptop.lines(t, "todo.txt"), want)
	want = "2026-12-25 Christmas\n2027-01-05 10:30 Team sync every:tue\n2027-01-13 15:00 Team sync replaces:2027-01-12"
	equal(t, "desktop events", desktop.lines(t, "calendar.txt"), want)

	// Another directory can sync with another space.
	work := computer{desktop.home, t.TempDir()}
	work.write(t, "Write report\n", "")
	for _, want := range []string{"new space", "existing space"} {
		if logs := work.run(t, "sync", "link", "work"); !strings.Contains(logs, want) {
			t.Errorf("got logs %s, want %q", logs, want)
		}
	}
	work.run(t, "sync")
	laptop.run(t, "sync")
	equal(t, "work tasks", work.lines(t, "todo.txt"), "Write report")
	if strings.Contains(laptop.read(t, "todo.txt"), "report") {
		t.Error("spaces are mixed up")
	}
	if _, _, err := work.try(t, "sync", "link", "personal"); err == nil {
		t.Error("changed the link without --replace")
	}
	if _, _, err := work.try(t, "sync", "link", "typo"); err == nil {
		t.Error("changed the link to a new space without --replace")
	}
	if logs := work.run(t, "sync", "link", "typo", "--replace"); !strings.Contains(logs, "new space") {
		t.Errorf("created a space without linking to it: got logs %s", logs)
	}

	// Another user has spaces of their own.
	stranger := newComputer(t)
	stranger.run(t, "sync", "login", url)
	stranger.run(t, "sync", "link", "personal")
	stranger.run(t, "sync")
	equal(t, "another user's tasks", stranger.read(t, "todo.txt"), "")
}

// Copies of the same files, such as from a shared folder, aren't duplicated.
func TestSyncCopies(t *testing.T) {
	url := startServer(t)
	one := newComputer(t)
	two := computer{one.home, t.TempDir()}
	one.run(t, "sync", "login", url)
	for _, c := range []computer{one, two} {
		c.write(t, "Call Mom\nCall Mom\nBuy milk\n", "2026-12-25 Christmas\n")
		c.run(t, "sync", "link", "personal")
		c.run(t, "sync")
	}
	equal(t, "tasks", two.read(t, "todo.txt"), one.read(t, "todo.txt"))
	equal(t, "events", two.read(t, "calendar.txt"), one.read(t, "calendar.txt"))
}

// The files hold a user's plans, and the token gives access to their account.
func TestPermissions(t *testing.T) {
	url := startServer(t)
	c := newComputer(t)
	c.run(t, "sync", "login", url)
	c.run(t, "sync", "link", "personal")
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{filepath.Join(config, "planner", "credentials.json"), filepath.Join(c.dir, ".planner", "plannerd.json")} {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s has mode %v", name, info.Mode())
		}
	}
}

// A mistyped subcommand must not sync.
func TestUnknownSubcommand(t *testing.T) {
	c := newComputer(t)
	if _, _, err := c.try(t, "sync", "lgoin"); err == nil || !strings.Contains(err.Error(), "unknown command") {
		t.Errorf("got error %v", err)
	}
}

func TestLoginInsecure(t *testing.T) {
	c := newComputer(t)
	if _, _, err := c.try(t, "sync", "login", "http://planner.example.com"); err == nil || !strings.Contains(err.Error(), "--insecure") {
		t.Errorf("got error %v", err)
	}
}
