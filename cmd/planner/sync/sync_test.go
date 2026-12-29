package sync

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"charm.land/log/v2"
	"github.com/spf13/cobra"

	"joelw.dev/planner/internal/db"
	"joelw.dev/planner/internal/server"
	"joelw.dev/planner/internal/server/servertest"
)

// computer has its own home directory, and one for tasks and events.
type computer struct {
	home, dir string
}

func newComputer(t *testing.T) computer {
	t.Helper()
	c := computer{t.TempDir(), t.TempDir()}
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

func (c computer) try(t *testing.T, args ...string) (stdout, messages string, err error) {
	t.Helper()
	return c.tryWith(t, io.Discard, args...)
}

func (c computer) tryWith(t *testing.T, stderr io.Writer, args ...string) (stdout, messages string, err error) {
	t.Helper()
	t.Setenv("HOME", c.home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("BROWSER", "true") // a command that does nothing
	t.Chdir(c.dir)
	var out, shown bytes.Buffer
	cmd := &cobra.Command{Use: "planner", SilenceUsage: true, SilenceErrors: true}
	cmd.AddCommand(NewCommand())
	cmd.SetArgs(args)
	cmd.SetOut(&out)
	cmd.SetErr(io.MultiWriter(&shown, stderr))
	err = cmd.ExecuteContext(log.WithContext(t.Context(), log.New(&shown)))
	return out.String(), shown.String(), err
}

func (c computer) run(t *testing.T, args ...string) (messages string) {
	t.Helper()
	_, messages, err := c.try(t, args...)
	if err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	return messages
}

// approver is a terminal with a user who approves the code that it shows.
type approver struct {
	t       *testing.T
	browser *servertest.Browser
}

func (a approver) Write(p []byte) (int, error) {
	if _, code, ok := strings.Cut(string(p), "/device?code="); ok {
		if err := a.browser.Approve(a.t.Context(), strings.TrimSpace(code)); err != nil {
			a.t.Error(err)
		}
	}
	return len(p), nil
}

func (c computer) login(t *testing.T, url string, b *servertest.Browser) {
	t.Helper()
	_, messages, err := c.tryWith(t, approver{t, b}, "sync", "login", url)
	if err != nil || !strings.Contains(messages, " as joel") {
		t.Fatalf("got %s, error %v", messages, err)
	}
}

func signUp(t *testing.T, url string) *servertest.Browser {
	t.Helper()
	b := servertest.NewBrowser(t, url, url)
	if err := b.SignUp(t.Context(), "joel", ""); err != nil {
		t.Fatal(err)
	}
	return b
}

func startServer(t *testing.T) string {
	t.Helper()
	var handler http.Handler
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	// Passkeys don't work with an IP address.
	url := strings.Replace(ts.URL, "127.0.0.1", "localhost", 1)
	store, err := db.Open(t.Context(), filepath.Join(t.TempDir(), "plannerd.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	s, err := server.New(store, server.Config{
		URL:      url,
		MaxUsers: 10,
		Logger:   slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	handler = s
	t.Cleanup(ts.Close)
	return url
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
	browser := signUp(t, url)
	desktop.login(t, url, browser)
	equal(t, "tasks before syncing", desktop.read(t, "todo.txt"), tasks)

	laptop.login(t, url, browser)
	if _, _, err := desktop.try(t, "sync"); err == nil || !strings.Contains(err.Error(), "planner sync link") {
		t.Errorf("syncing without a link: got error %v", err)
	}
	desktop.run(t, "sync", "link")
	laptop.run(t, "sync", "link", "personal")

	// A dry run changes nothing.
	if messages := desktop.run(t, "sync", "-n"); !strings.Contains(messages, "Christmas") || strings.Contains(messages, "id:") {
		t.Errorf("got %s", messages)
	}
	equal(t, "tasks after a dry run", desktop.read(t, "todo.txt"), tasks)

	desktop.run(t, "sync")
	laptop.run(t, "sync")
	equal(t, "tasks", laptop.read(t, "todo.txt"), desktop.read(t, "todo.txt"))
	equal(t, "events", laptop.read(t, "calendar.txt"), desktop.read(t, "calendar.txt"))
	if n := strings.Count(desktop.read(t, "todo.txt"), " id:"); n != 3 {
		t.Errorf("%d tasks have an ID", n)
	}
	if messages := desktop.run(t, "sync"); !strings.Contains(messages, "Already in sync") {
		t.Errorf("syncing again: got %s", messages)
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
	if messages := laptop.run(t, "sync"); !strings.Contains(messages, "keeping both") {
		t.Errorf("got %s", messages)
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
		if messages := work.run(t, "sync", "link", "work"); !strings.Contains(messages, want) {
			t.Errorf("got %s, want %q", messages, want)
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
	if messages := work.run(t, "sync", "link", "typo", "--replace"); !strings.Contains(messages, "new space") {
		t.Errorf("created a space without linking to it: got %s", messages)
	}

	// Another user has spaces of their own.
	stranger := newComputer(t)
	stranger.login(t, url, signUp(t, url))
	stranger.run(t, "sync", "link", "personal")
	stranger.run(t, "sync")
	equal(t, "another user's tasks", stranger.read(t, "todo.txt"), "")
}

// Copies of the same files, such as from a shared folder, aren't duplicated.
func TestSyncCopies(t *testing.T) {
	url := startServer(t)
	one := newComputer(t)
	two := computer{one.home, t.TempDir()}
	one.login(t, url, signUp(t, url))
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
	c.login(t, url, signUp(t, url))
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

func TestLogout(t *testing.T) {
	url := startServer(t)
	browser := signUp(t, url)
	c, other := newComputer(t), newComputer(t)
	for _, c := range []computer{c, other} {
		c.login(t, url, browser)
		c.run(t, "sync", "link")
		c.run(t, "sync")
	}
	if _, _, err := c.try(t, "sync", "logout", "https://other.example.com"); err == nil || !strings.Contains(err.Error(), "not logged in") {
		t.Errorf("logging out of another server: got error %v", err)
	}
	credentials := func() string {
		t.Helper()
		config, err := os.UserConfigDir()
		if err != nil {
			t.Fatal(err)
		}
		return filepath.Join(config, "planner", "credentials.json")
	}
	c.run(t, "sync") // it's still logged in
	saved, err := os.ReadFile(credentials())
	if err != nil {
		t.Fatal(err)
	}
	if messages := c.run(t, "sync", "logout"); !strings.Contains(messages, "Logged out") || strings.Contains(messages, "!") {
		t.Errorf("got %s", messages)
	}
	for _, args := range [][]string{{"sync"}, {"sync", "logout"}} {
		if _, _, err := c.try(t, args...); err == nil || !strings.Contains(err.Error(), "not logged in") {
			t.Errorf("%v after logging out: got error %v", args, err)
		}
	}
	// The server doesn't accept the old token either, and logging out with it is fine.
	if err := os.WriteFile(credentials(), saved, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.try(t, "sync"); err == nil || !strings.Contains(err.Error(), "not logged in") {
		t.Errorf("syncing with the old token: got error %v", err)
	}
	c.run(t, "sync", "logout")
	other.run(t, "sync") // other computers stay logged in
}

// Logging out has to work even if the server is gone.
func TestLogoutUnreachable(t *testing.T) {
	c := newComputer(t)
	t.Setenv("HOME", c.home)
	t.Setenv("XDG_CONFIG_HOME", "")
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(config, "planner", "credentials.json")
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		t.Fatal(err)
	}
	const server = "http://localhost:1" // nothing listens on this port
	if err := os.WriteFile(name, []byte(`{"current": "`+server+`", "tokens": {"`+server+`": "pln_secret"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if messages := c.run(t, "sync", "logout"); !strings.Contains(messages, "Logged out here only") {
		t.Errorf("got %s", messages)
	}
	if data, err := os.ReadFile(name); err != nil || strings.Contains(string(data), "pln_secret") {
		t.Errorf("the token is still saved: %s, %v", data, err)
	}
}

// A mistyped subcommand must not sync.
func TestUnknownSubcommand(t *testing.T) {
	c := newComputer(t)
	if _, _, err := c.try(t, "sync", "lgoin"); err == nil || !strings.Contains(err.Error(), "unknown command") {
		t.Errorf("got error %v", err)
	}
}

func TestLoginAddress(t *testing.T) {
	c := newComputer(t)
	for address, want := range map[string]string{
		"http://planner.example.com": "https://",
		"https://192.0.2.1":          "IP address",
		"http://127.0.0.1:8080":      "IP address",
		"planner.example.com":        "invalid server address",
	} {
		if _, _, err := c.try(t, "sync", "login", address); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got error %v, want %q", address, err, want)
		}
	}
}

func TestSyncShared(t *testing.T) {
	url := startServer(t)
	owner, member := signUp(t, url), signUp(t, url)
	theirs, own := newComputer(t), newComputer(t)
	theirs.login(t, url, owner)
	own.login(t, url, member)
	theirs.write(t, "Buy milk\n", "")
	theirs.run(t, "sync", "link")
	theirs.run(t, "sync")

	do := func(b *servertest.Browser, method, path string, form neturl.Values) servertest.Response {
		t.Helper()
		res, err := b.Do(t.Context(), method, path, form)
		if err != nil || res.Status != http.StatusOK {
			t.Fatalf("%s %s: got %+v, %v", method, path, res, err)
		}
		return res
	}
	res := do(owner, "GET", "/spaces", nil)
	space := regexp.MustCompile(`href="/spaces/(\w+)"`).FindStringSubmatch(res.Body)[1]
	res = do(owner, "POST", "/spaces/"+space+"/invites", neturl.Values{})
	code := regexp.MustCompile(`/join\?code=(\w+)`).FindStringSubmatch(res.Body)[1]
	do(member, "POST", "/join", neturl.Values{"code": {code}})

	// The default is still their own space, though the shared one has the same name.
	own.run(t, "sync", "link")
	own.run(t, "sync")
	equal(t, "own tasks", own.read(t, "todo.txt"), "")

	shared := computer{own.home, t.TempDir()}
	shared.write(t, "Buy bread\n", "")
	shared.run(t, "sync", "link", space)
	shared.run(t, "sync")
	theirs.run(t, "sync")
	for _, c := range []computer{shared, theirs} {
		equal(t, "shared tasks", c.lines(t, "todo.txt"), "Buy bread\nBuy milk")
	}

	do(member, "POST", "/spaces/"+space+"/leave", neturl.Values{})
	if _, _, err := shared.try(t, "sync"); err == nil || !strings.Contains(err.Error(), "no longer have access") {
		t.Errorf("syncing after leaving: got error %v", err)
	}
	equal(t, "tasks after leaving", shared.lines(t, "todo.txt"), "Buy bread\nBuy milk")
}

func TestInviteAndJoin(t *testing.T) {
	url := startServer(t)
	owner := newComputer(t)
	owner.login(t, url, signUp(t, url))
	owner.write(t, "Buy milk\n", "")
	if _, _, err := owner.try(t, "sync", "invite"); err == nil || !strings.Contains(err.Error(), "planner sync link") {
		t.Errorf("inviting without a link: got error %v", err)
	}
	owner.run(t, "sync", "link")
	owner.run(t, "sync")
	invite := func(args ...string) (link, code string) {
		t.Helper()
		out, _, err := owner.try(t, append([]string{"sync", "invite"}, args...)...)
		match := regexp.MustCompile(`(?s)(http\S+/join\?code=(\w+))\n.*planner sync join (\w+)\n`).FindStringSubmatch(out)
		if err != nil || match == nil || match[2] != match[3] {
			t.Fatalf("got %s, %v", out, err)
		}
		return match[1], match[2]
	}
	fails := func(c computer, want string, args ...string) {
		t.Helper()
		if _, _, err := c.try(t, append([]string{"sync"}, args...)...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: got error %v, want %q", args, err, want)
		}
	}
	fails(owner, `don't have a space "typo"`, "invite", "typo")

	// A link is enough for someone new, in a directory without files.
	link, code := invite()
	member := computer{t.TempDir(), t.TempDir()}
	fails(member, "invite's link", "join", code)
	fails(member, "invalid invite", "join", url+"/other?code="+code)
	browser := signUp(t, url)
	_, messages, err := member.tryWith(t, approver{t, browser}, "sync", "join", link)
	if err != nil || !strings.Contains(messages, "of joel") {
		t.Fatalf("got %s, error %v", messages, err)
	}
	equal(t, "tasks", member.lines(t, "todo.txt"), "Buy milk")
	fails(member, "only the owner", "invite")

	// Neither a linked directory nor saying no uses up the invite.
	_, code = invite("personal")
	other := newComputer(t)
	other.login(t, url, signUp(t, url))
	other.run(t, "sync", "link")
	fails(other, "already linked", "join", code)
	private := computer{other.home, t.TempDir()}
	private.write(t, "Buy bread\n", "")
	fails(private, "didn't join", "join", code)
	private.run(t, "sync", "join", strings.ToLower(code), "--yes")
	owner.run(t, "sync")
	equal(t, "shared tasks", owner.lines(t, "todo.txt"), "Buy bread\nBuy milk")

	fails(computer{other.home, t.TempDir()}, "already used", "join", code)
}
