// Package api has the types of plannerd's REST API, and a client for it.
//
// Requests need an "Authorization: Bearer <token>" header, except to log in.
// Writing an item needs If-Match with its revision, or "If-None-Match: *" to
// create it, and fails with status 412 if it has changed. Listing changes fails
// with 410 if the server doesn't know the cursor.
package api

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// LoginRequest starts a login, which the user approves in a browser.
type LoginRequest struct {
	Computer string `json:"computer"` // name shown to the user
}

// PendingLogin is a login that waits to be approved.
type PendingLogin struct {
	Secret    string `json:"secret"`    // for [PollRequest], never shown
	Code      string `json:"code"`      // for the user to compare
	URL       string `json:"url"`       // the server's own address
	ExpiresIn int    `json:"expiresIn"` // in seconds
}

// ApproveURL returns the page where the user can approve the login with a code, on
// the server at a URL.
func ApproveURL(server, code string) string {
	return server + "/approve?" + url.Values{"code": {code}}.Encode()
}

// PollRequest checks whether a login was approved.
type PollRequest struct {
	Secret string `json:"secret"`
}

// Login is the result of a [PollRequest].
type Login struct {
	Token   string `json:"token"` // empty until the login is approved
	Account string `json:"account"`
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

// ItemRequest creates or replaces an item.
type ItemRequest struct {
	Text string `json:"text"`
}

// Error is the body of a response with an error status.
type Error struct {
	Error string `json:"error"`
}

// ParseURL checks the address of a server, and returns it in a standard form.
// Browsers only allow passkeys for hosts with a name, and need HTTPS for all but
// localhost.
func ParseURL(s string) (string, error) {
	u, err := url.Parse(s)
	if err != nil {
		return "", err
	}
	host := strings.ToLower(u.Hostname())
	if u.Scheme != "http" && u.Scheme != "https" || host == "" {
		return "", fmt.Errorf("invalid server address %q, want one like https://planner.example.com", s)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return "", errors.New("the server address can only have a scheme, host and port")
	}
	if net.ParseIP(host) != nil {
		return "", errors.New("the server address can't be an IP address, as passkeys need a name such as localhost")
	}
	if u.Scheme == "http" && host != "localhost" {
		return "", errors.New("the server address must start with https://, unless it's localhost")
	}
	// Browsers leave out the default port, and passkeys need the same origin.
	port := u.Port()
	if port == "" || u.Scheme == "http" && port == "80" || u.Scheme == "https" && port == "443" {
		return u.Scheme + "://" + host, nil
	}
	return u.Scheme + "://" + host + ":" + port, nil
}
