package planner

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/syncer"
	"joelw.dev/planner/todotxt"
)

var (
	// ErrNotLoggedIn means that the user has to log in to a server.
	ErrNotLoggedIn = errors.New(`not logged in, run "planner sync login"`)
	// ErrNotLinked means that the current directory doesn't sync with a space.
	ErrNotLinked = errors.New(`this directory isn't linked to a space, run "planner sync link"`)
	// ErrLinked means that the current directory syncs with another space.
	ErrLinked = errors.New("this directory is already linked to another space")
)

// defaultServer is set by the linker in releases, see .goreleaser.yaml.
var defaultServer string

// DefaultServer returns the address of the server to use unless the user chooses
// another. Other than in releases, that's plannerd on this computer.
func DefaultServer() string { return cmp.Or(defaultServer, "http://localhost:8080") }

// LoginServer returns the address of the server to log in to unless the user chooses
// another. It's the one that the current directory syncs with, or [DefaultServer].
func LoginServer() (string, error) {
	link, err := LoadLink()
	if errors.Is(err, ErrNotLinked) {
		return DefaultServer(), nil
	}
	if err != nil {
		return "", err
	}
	return link.Server, nil
}

// Credentials are for the servers that the user is logged in to. They're the
// same for all directories.
type Credentials struct {
	Current string            `json:"current"` // the last server logged in to
	Tokens  map[string]string `json:"tokens"`  // by server
}

func credentialsFile() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "planner", "credentials.json"), err
}

func loadCredentials() (Credentials, error) {
	c := Credentials{}
	name, err := credentialsFile()
	if err != nil {
		return c, err
	}
	if err := loadJSON(name, &c); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return c, err
	}
	if c.Tokens == nil {
		c.Tokens = make(map[string]string)
	}
	return c, nil
}

func (c Credentials) save() error {
	name, err := credentialsFile()
	if err != nil {
		return err
	}
	return saveJSON(name, c)
}

// Connect returns a client for a server that the user is logged in to. If server
// is empty, it's the last one they logged in to. The server is also returned with
// ErrNotLoggedIn, if there is one.
func Connect(server string) (*api.Client, string, error) {
	c, err := loadCredentials()
	if err != nil {
		return nil, "", err
	}
	if server == "" {
		server = c.Current
	}
	token := c.Tokens[server]
	if token == "" {
		return nil, server, ErrNotLoggedIn
	}
	return api.NewClient(server, token), server, nil
}

// How long to wait before checking whether a login was approved. It starts short,
// and doubles up to the longest.
const (
	minPollInterval = 100 * time.Millisecond
	maxPollInterval = 2 * time.Second
)

// Login logs in to a server once the user approves it in a browser, and saves the
// credentials. It returns the name of the account. Before waiting, it calls show
// with a code for the user to compare and a link to the page, which it also opens
// if it can.
func Login(ctx context.Context, server string, show func(code, link string)) (account string, err error) {
	if server, err = api.ParseURL(server); err != nil {
		return "", err
	}
	client := api.NewClient(server, "")
	pending, err := client.StartLogin(ctx, computerName())
	if err != nil {
		return "", err
	}
	// Passkeys wouldn't work with another address.
	if pending.URL != server {
		return "", fmt.Errorf("the server says its address is %s, not %s", pending.URL, server)
	}
	link := api.DeviceURL(server, pending.Code)
	show(pending.Code, link)
	openBrowser(link)

	login, err := waitForLogin(ctx, client, pending)
	if err != nil {
		return "", err
	}
	c, err := loadCredentials()
	if err != nil {
		return "", err
	}
	c.Current = server
	c.Tokens[server] = login.Token
	return login.Account, c.save()
}

// Logout logs out of a server, or of the last one that the user logged in to if
// it's empty. It returns the server's address. The credentials are removed even if
// the server can't be told, in which case the error is a [*RevokeError].
func Logout(ctx context.Context, server string) (string, error) {
	c, err := loadCredentials()
	if err != nil {
		return "", err
	}
	if server == "" {
		server = c.Current
	} else if server, err = api.ParseURL(server); err != nil {
		return "", err
	}
	token := c.Tokens[server]
	if token == "" {
		return "", ErrNotLoggedIn
	}
	revokeErr := api.NewClient(server, token).Logout(ctx)
	delete(c.Tokens, server)
	if c.Current == server {
		c.Current = ""
	}
	if err := c.save(); err != nil {
		return "", err
	}
	// The token may have expired, or been removed on the website.
	if revokeErr != nil && !errors.Is(revokeErr, api.ErrUnauthorized) {
		return server, &RevokeError{revokeErr}
	}
	return server, nil
}

// RevokeError means that a server couldn't be told that the user logged out, so
// the token that they had still works.
type RevokeError struct{ Err error }

func (e *RevokeError) Error() string { return "the server couldn't be told: " + e.Err.Error() }
func (e *RevokeError) Unwrap() error { return e.Err }

func waitForLogin(ctx context.Context, client *api.Client, pending api.PendingLogin) (api.Login, error) {
	expired := time.After(time.Duration(pending.ExpiresIn) * time.Second)
	for interval := minPollInterval; ; interval = min(2*interval, maxPollInterval) {
		select {
		case <-ctx.Done():
			return api.Login{}, ctx.Err()
		case <-expired:
			return api.Login{}, errors.New("the login expired, try again")
		case <-time.After(interval):
		}
		login, err := client.PollLogin(ctx, pending.Secret)
		// The connection may come back, such as after the computer was asleep.
		_, unreachable := errors.AsType[*url.Error](err)
		if unreachable || errors.Is(err, api.ErrTooManyRequests) {
			continue
		}
		if err != nil || login.Token != "" {
			return login, err
		}
	}
}

// computerName returns a name for the user to recognize this computer by.
func computerName() string {
	name, err := os.Hostname()
	name = strings.TrimSuffix(name, ".local")
	if err != nil || name == "" {
		return "unknown computer"
	}
	return name
}

// openBrowser opens a link if there's a browser on the user's screen. It's fine if
// that fails, as they can open the link themselves.
func openBrowser(link string) {
	var cmd *exec.Cmd
	switch browser := os.Getenv("BROWSER"); {
	case browser != "":
		cmd = exec.Command(browser, link)
	case os.Getenv("SSH_CONNECTION") != "":
		return // it would open on the other computer
	case runtime.GOOS == "darwin":
		cmd = exec.Command("open", link)
	case runtime.GOOS == "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", link)
	case os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "":
		cmd = exec.Command("xdg-open", link)
	default:
		return
	}
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}

// linkFile holds the [Link] of the current directory. Each remote service would
// have a file of its own.
var linkFile = filepath.Join(stateDir, "plannerd.json")

// linkMu is held while using linkFile, as a sync saves it at the end.
var linkMu sync.Mutex

// Link is the space that the current directory syncs with.
type Link struct {
	Server string       `json:"server"`
	Space  api.Space    `json:"space"`
	Tasks  syncer.State `json:"tasks"`
	Events syncer.State `json:"events"`
}

// LoadLink returns the link of the current directory, or ErrNotLinked.
func LoadLink() (*Link, error) {
	var l Link
	err := loadJSON(linkFile, &l)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotLinked
	}
	return &l, err
}

// Linked reports whether the current directory is linked to a space.
func Linked() bool {
	_, err := os.Stat(linkFile)
	return !errors.Is(err, fs.ErrNotExist)
}

// forgetSynced makes the next sync of a file its first. Otherwise, the items that
// it had would seem to have been deleted by the user.
func forgetSynced(name string) error {
	l, err := LoadLink()
	if errors.Is(err, ErrNotLinked) {
		return nil
	}
	if err != nil {
		return err
	}
	switch name {
	case TasksFile:
		l.Tasks = syncer.State{}
	case EventsFile:
		l.Events = syncer.State{}
	}
	return l.save()
}

// DefaultSpace is the name of the space that new accounts have.
const DefaultSpace = "personal"

// findSpace returns the space with a name or ID, or nothing if there is none. The
// user's own spaces come before those of others.
func findSpace(spaces []api.Space, space string) ([]api.Space, error) {
	var found []api.Space
	for _, s := range spaces {
		if s.ID == space {
			return []api.Space{s}, nil
		}
		if s.Name == space {
			found = append(found, s)
		}
	}
	// Others can share spaces with the same name, such as the default one.
	if own := slices.DeleteFunc(slices.Clone(found), func(s api.Space) bool { return s.Owner != "" }); len(own) > 0 {
		found = own
	}
	if len(found) > 1 {
		var ids []string
		for _, s := range found {
			ids = append(ids, s.ID)
		}
		return nil, fmt.Errorf("there are %d spaces named %q, use an ID instead: %s", len(found), space, strings.Join(ids, ", "))
	}
	return found, nil
}

// LinkSpace links the current directory to a space, given its name or ID, on a
// server from [Connect]. The user's own spaces come before those of others. If there is none, it creates one with that name, which
// it reports. If the directory is already linked to another space, it returns
// ErrLinked unless replace is set.
func LinkSpace(ctx context.Context, client *api.Client, server, space string, replace bool) (l *Link, created bool, err error) {
	spaces, err := client.Spaces(ctx)
	if err != nil {
		return nil, false, err
	}
	found, err := findSpace(spaces, space)
	if err != nil {
		return nil, false, err
	}

	old, err := LoadLink()
	switch {
	case errors.Is(err, ErrNotLinked):
	case err != nil:
		return nil, false, err
	case len(found) == 1 && old.Server == server && old.Space.ID == found[0].ID:
		return old, false, nil // keep what was synced
	case !replace:
		return nil, false, ErrLinked
	}
	if len(found) == 0 {
		s, err := client.CreateSpace(ctx, space)
		if err != nil {
			return nil, false, err
		}
		found, created = []api.Space{s}, true
	}
	l = &Link{Server: server, Space: found[0]}
	return l, created, l.save()
}

// DirectorySpaces returns the user's spaces on the server that the current directory
// syncs with or, if it isn't linked, on the last one that they logged in to. It also
// returns the server, which with ErrNotLoggedIn is the one to log in to, or empty
// if that's up to the user.
func DirectorySpaces(ctx context.Context) (server string, spaces []api.Space, err error) {
	link, err := LoadLink()
	if err == nil {
		server = link.Server
	} else if !errors.Is(err, ErrNotLinked) {
		return "", nil, err
	}
	client, server, err := Connect(server)
	if err != nil {
		return server, nil, err
	}
	spaces, err = client.Spaces(ctx)
	if errors.Is(err, api.ErrUnauthorized) {
		err = ErrNotLoggedIn
	}
	return server, spaces, err
}

func (l *Link) save() error {
	if err := createStateDir(); err != nil {
		return err
	}
	return saveJSON(linkFile, l)
}

// SyncedChange is a change to an item of a kind.
type SyncedChange struct {
	Kind string
	syncer.Change
}

// Noun returns what the item is, such as "task".
func (c SyncedChange) Noun() string { return strings.TrimSuffix(c.Kind, "s") }

// String says what was done, such as "Sent new task 'Call Mom'".
func (c SyncedChange) String() string {
	verb := "Received"
	if c.Sent {
		verb = "Sent"
	}
	switch c.Op {
	case syncer.Create:
		verb += " new"
	case syncer.Update:
		verb += " changed"
	case syncer.Delete:
		verb += " removed"
	case syncer.Copy:
		verb = "Changed here and elsewhere, keeping both versions of"
	}
	first, _, _ := strings.Cut(c.Item.Text, "\n")
	switch c.Kind {
	case KindTasks:
		return TaskLog(verb, todotxt.ParseTask(first))
	case KindEvents:
		if e, err := calendartxt.ParseEvent(first, time.Local); err == nil {
			return EventLog(verb, e)
		}
	}
	return verb + " " + c.Noun() + " '" + first + "'"
}

// Sync syncs the tasks and events in the current directory with the space that
// it's linked to. The link and changes are returned even if there is an error, if
// it got that far. A dry run only finds the changes.
func Sync(ctx context.Context, dryRun bool) (*Link, []SyncedChange, error) {
	linkMu.Lock()
	defer linkMu.Unlock()
	link, err := LoadLink()
	if err != nil {
		return nil, nil, err
	}
	client, _, err := Connect(link.Server)
	if err != nil {
		return link, nil, err
	}
	changes, err := link.Sync(ctx, client, dryRun)
	if !dryRun {
		for _, c := range changes {
			slog.DebugContext(ctx, c.String())
		}
	}
	if errors.Is(err, api.ErrUnauthorized) {
		err = ErrNotLoggedIn
	}
	if errors.Is(err, api.ErrNotFound) {
		err = fmt.Errorf("you no longer have access to the space %q, use \"planner sync link --replace\" to add everything here to another one", link.Space.Name)
	}
	return link, changes, err
}

// Sync syncs the tasks and events in the current directory. It returns what
// changed even if there is an error. A dry run only finds the changes.
func (l *Link) Sync(ctx context.Context, client *api.Client, dryRun bool) ([]SyncedChange, error) {
	var all []SyncedChange
	for _, k := range []struct {
		kind  string
		state *syncer.State
		sync  func(context.Context, syncer.Provider, syncer.State, bool) (syncer.State, []syncer.Change, error)
	}{
		{KindTasks, &l.Tasks, SyncTasks},
		{KindEvents, &l.Events, SyncEvents},
	} {
		state, changes, err := k.sync(ctx, client.Provider(l.Space.ID, k.kind), *k.state, dryRun)
		for _, c := range changes {
			all = append(all, SyncedChange{k.kind, c})
		}
		if !dryRun {
			*k.state = state
			err = errors.Join(err, l.save())
		}
		if err != nil {
			return all, err
		}
	}
	return all, nil
}

func loadJSON(name string, v any) error {
	data, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// saveJSON saves v to a file that only the user can read, creating it and its
// directory if needed.
func saveJSON(name string, v any) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	if _, err := os.Stat(name); errors.Is(err, fs.ErrNotExist) {
		if err := os.WriteFile(name, []byte("{}\n"), 0o600); err != nil {
			return err
		}
	}
	return replaceFile(name, func(w io.Writer) error {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	})
}
