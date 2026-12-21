package planner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/syncer"
)

var (
	// ErrNotLoggedIn means that the user has to log in to a server.
	ErrNotLoggedIn = errors.New(`not logged in, run "planner sync login <server>"`)
	// ErrNotLinked means that the current directory doesn't sync with a space.
	ErrNotLinked = errors.New(`this directory isn't linked to a space, run "planner sync link"`)
	// ErrLinked means that the current directory syncs with another space.
	ErrLinked = errors.New("this directory is already linked to another space")
	// ErrInsecure means that others on the network could read what's sent to a
	// server.
	ErrInsecure = errors.New("the server doesn't use HTTPS, so others on the network could read your tasks and log in as you")
)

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

// Connect returns a client for a server that the user is logged in to. If server
// is empty, it's the last one they logged in to.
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
		return nil, "", ErrNotLoggedIn
	}
	return api.NewClient(server, token), server, nil
}

// LoginOptions configure [Login].
type LoginOptions struct {
	Key      string // file with the SSH key, or empty to look for one
	Code     string // needed by some servers to create an account
	Insecure bool   // allow a server that others on the network can listen to
}

// Login logs in to a server with an SSH key, and saves the credentials. It
// reports whether that created an account. The user may be asked for the key's
// passphrase in the terminal, and messages about that are written to stderr.
func Login(ctx context.Context, server string, opts LoginOptions, stderr io.Writer) (created bool, err error) {
	if server, err = api.ParseURL(server); err != nil {
		return false, err
	}
	if !opts.Insecure && !isPrivate(server) {
		return false, ErrInsecure
	}
	if opts.Key == "" {
		if opts.Key, err = findKey(); err != nil {
			return false, err
		}
	}

	client := api.NewClient(server, "")
	challenge, err := client.Challenge(ctx)
	if err != nil {
		return false, err
	}
	// Signing for another address could let the server log in there as the user.
	if challenge.URL != server {
		return false, fmt.Errorf("the server says its address is %s, not %s", challenge.URL, server)
	}
	signature, err := sign(ctx, opts.Key, challenge.Message(), stderr)
	if err != nil {
		return false, err
	}
	login, err := client.Login(ctx, api.LoginRequest{
		Challenge: challenge.Challenge,
		Signature: string(signature),
		Code:      opts.Code,
	})
	if err != nil {
		return false, err
	}

	c, err := loadCredentials()
	if err != nil {
		return false, err
	}
	c.Current = server
	c.Tokens[server] = login.Token
	name, err := credentialsFile()
	if err != nil {
		return false, err
	}
	return login.Created, saveJSON(name, c)
}

// isPrivate reports whether what's sent to a server can't be read on the network.
func isPrivate(server string) bool {
	u, err := url.Parse(server)
	if err != nil {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Scheme == "https" || u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
}

func findKey() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	for _, name := range []string{"id_ed25519", "id_ecdsa", "id_rsa", "id_ed25519_sk", "id_ecdsa_sk"} {
		// The private key may only be in ssh-agent.
		for _, name := range []string{name, name + ".pub"} {
			name = filepath.Join(home, ".ssh", name)
			if _, err := os.Stat(name); err == nil {
				return name, nil
			}
		}
	}
	return "", errors.New("no SSH key found, create one with ssh-keygen or use --key")
}

// sign signs message with ssh-keygen, which supports ssh-agent, passphrases and
// hardware keys.
func sign(ctx context.Context, key string, message []byte, stderr io.Writer) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "ssh-keygen", "-Y", "sign", "-n", api.SignatureNamespace, "-f", key)
	cmd.Stdin = bytes.NewReader(message)
	cmd.Stderr = stderr
	signature, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("signing with %s: %w", key, err)
	}
	return signature, nil
}

// linkFile holds the [Link] of the current directory. Each remote service would
// have a file of its own.
var linkFile = filepath.Join(".planner", "plannerd.json")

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

// DefaultSpace is the name of the space that new accounts have.
const DefaultSpace = "personal"

// LinkSpace links the current directory to a space, given its name or ID, on a
// server from [Connect]. If there is none, it creates one with that name, which
// it reports. If the directory is already linked to another space, it returns
// ErrLinked unless replace is set.
func LinkSpace(ctx context.Context, client *api.Client, server, space string, replace bool) (l *Link, created bool, err error) {
	spaces, err := client.Spaces(ctx)
	if err != nil {
		return nil, false, err
	}
	var found []api.Space
	for _, s := range spaces {
		if s.ID == space {
			found = []api.Space{s}
			break
		}
		if s.Name == space {
			found = append(found, s)
		}
	}
	if len(found) > 1 {
		var ids []string
		for _, s := range found {
			ids = append(ids, s.ID)
		}
		return nil, false, fmt.Errorf("there are %d spaces named %q, use an ID instead: %s", len(found), space, strings.Join(ids, ", "))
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

func (l *Link) save() error {
	if err := saveJSON(linkFile, l); err != nil {
		return err
	}
	// Keep the directory out of the user's repository, if there is one.
	ignore := filepath.Join(filepath.Dir(linkFile), ".gitignore")
	if _, err := os.Stat(ignore); errors.Is(err, fs.ErrNotExist) {
		return os.WriteFile(ignore, []byte("*\n"), 0o600)
	}
	return nil
}

// SyncedChange is a change to an item of a kind.
type SyncedChange struct {
	Kind string
	syncer.Change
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
