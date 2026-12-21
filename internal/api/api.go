// Package api has the types of plannerd's REST API, and a client for it.
package api

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// SignatureNamespace is the SSH signature namespace used to log in.
const SignatureNamespace = "plannerd-login"

// Challenge is something for a client to sign, to prove that it has a key.
type Challenge struct {
	Challenge string `json:"challenge"`
	URL       string `json:"url"` // the server's own address
}

// Message is what a client signs to log in to the server at a URL. Including the
// URL keeps a server from using the signature to log in to another.
func (c Challenge) Message() []byte {
	return fmt.Appendf(nil, "Log in to plannerd at %s\n%s\n", c.URL, c.Challenge)
}

// LoginRequest logs in with a key, or creates an account if the key is new.
type LoginRequest struct {
	Challenge string `json:"challenge"`
	Signature string `json:"signature"`      // armored, by ssh-keygen -Y sign
	Code      string `json:"code,omitempty"` // needed by some servers to create an account
}

// Login is the result of a [LoginRequest].
type Login struct {
	Token   string `json:"token"`
	Created bool   `json:"created"` // whether this created an account
}

// Space is a set of tasks and events.
type Space struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SpaceRequest creates or renames a space.
type SpaceRequest struct {
	Name string `json:"name"`
}

// Key is an SSH key that can log in to an account.
type Key struct {
	Fingerprint string `json:"fingerprint"`
	PublicKey   string `json:"publicKey"` // in the authorized_keys format
	CreatedAt   string `json:"createdAt"`
}

// KeyRequest adds a key to an account.
type KeyRequest struct {
	PublicKey string `json:"publicKey"`
}

// ItemRequest creates or replaces an item.
type ItemRequest struct {
	Text string `json:"text"`
}

// Error is the body of a response with an error status.
type Error struct {
	Error string `json:"error"`
}

// ParseURL checks the address of a server, and returns it in a standard form.
func ParseURL(s string) (string, error) {
	u, err := url.Parse(s)
	if err != nil {
		return "", err
	}
	if u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return "", fmt.Errorf("invalid server address %q, want one like https://planner.example.com", s)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return "", errors.New("the server address can only have a scheme, host and port")
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}
