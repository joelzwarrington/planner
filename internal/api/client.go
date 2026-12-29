package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"joelw.dev/planner/internal/syncer"
)

// ErrUnauthorized means that the client isn't logged in.
var ErrUnauthorized = errors.New("not logged in")

// ErrTooManyRequests means that the client has to wait before trying again.
var ErrTooManyRequests = errors.New("too many requests, try again in a minute")

// ErrNotFound means that something doesn't exist, or that the user has no access to
// it.
var ErrNotFound = errors.New("not found")

// notFoundError is an ErrNotFound with the server's message.
type notFoundError string

func (e notFoundError) Error() string        { return string(e) }
func (e notFoundError) Is(target error) bool { return target == ErrNotFound }

// Client makes requests to a server.
type Client struct {
	url   string
	token string
	http  http.Client
}

// NewClient returns a client for the server at a URL from [ParseURL]. The token
// may be empty to log in.
func NewClient(url, token string) *Client {
	return &Client{url: url, token: token, http: http.Client{Timeout: 30 * time.Second}}
}

// StartLogin starts a login, for the user to approve.
func (c *Client) StartLogin(ctx context.Context, computer string) (PendingLogin, error) {
	var out PendingLogin
	err := c.do(ctx, http.MethodPost, "/api/logins", nil, LoginRequest{Computer: computer}, &out)
	return out, err
}

// PollLogin returns the result of a login, given its secret. The token is empty if
// the user hasn't approved it yet.
func (c *Client) PollLogin(ctx context.Context, secret string) (Login, error) {
	var out Login
	err := c.do(ctx, http.MethodPost, "/api/logins/poll", nil, PollRequest{Secret: secret}, &out)
	return out, err
}

// Logout makes the client's token stop working.
func (c *Client) Logout(ctx context.Context) error {
	return c.do(ctx, http.MethodDelete, "/api/token", nil, nil, nil)
}

// Spaces lists the user's spaces.
func (c *Client) Spaces(ctx context.Context) ([]Space, error) {
	var out []Space
	err := c.do(ctx, http.MethodGet, "/api/spaces", nil, nil, &out)
	return out, err
}

// CreateSpace creates a space.
func (c *Client) CreateSpace(ctx context.Context, name string) (Space, error) {
	var out Space
	err := c.do(ctx, http.MethodPost, "/api/spaces", nil, SpaceRequest{Name: name}, &out)
	return out, err
}

// CreateInvite creates an invite to a space, which the user must own.
func (c *Client) CreateInvite(ctx context.Context, space string) (Invite, error) {
	var out Invite
	err := c.do(ctx, http.MethodPost, "/api/spaces/"+url.PathEscape(space)+"/invites", nil, nil, &out)
	return out, err
}

// JoinSpace joins the space that an invite is for, given its code.
func (c *Client) JoinSpace(ctx context.Context, code string) (Space, error) {
	var out Space
	err := c.do(ctx, http.MethodPost, "/api/join", nil, JoinRequest{Code: code}, &out)
	return out, err
}

// Provider returns a provider for the items in a space with a kind, "tasks" or
// "events".
func (c *Client) Provider(space, kind string) syncer.Provider {
	return provider{c, "/api/spaces/" + url.PathEscape(space) + "/" + kind}
}

type provider struct {
	client *Client
	path   string
}

func (p provider) Changes(ctx context.Context, cursor string) (syncer.Changes, error) {
	var out syncer.Changes
	path := p.path
	if cursor != "" {
		path += "?" + url.Values{"cursor": {cursor}}.Encode()
	}
	err := p.client.do(ctx, http.MethodGet, path, nil, nil, &out)
	return out, err
}

func (p provider) Put(ctx context.Context, item syncer.Item) (syncer.Item, error) {
	header := http.Header{"If-None-Match": {"*"}}
	if item.Revision != "" {
		header = http.Header{"If-Match": {ETag(item.Revision)}}
	}
	var out syncer.Item
	err := p.client.do(ctx, http.MethodPut, p.path+"/"+url.PathEscape(item.ID), header, ItemRequest{Text: item.Text}, &out)
	return out, err
}

func (p provider) Delete(ctx context.Context, id, revision string) error {
	header := http.Header{"If-Match": {ETag(revision)}}
	return p.client.do(ctx, http.MethodDelete, p.path+"/"+url.PathEscape(id), header, nil, nil)
}

// ETag formats a revision for use in a header.
func ETag(revision string) string { return `"` + revision + `"` }

// do makes a request. The body and out may be nil.
func (c *Client) do(ctx context.Context, method, path string, header http.Header, body, out any) error {
	var r io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.url+path, r)
	if err != nil {
		return err
	}
	for name, values := range header {
		req.Header[name] = values
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := c.http.Do(req)
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		return &UnreachableError{c.url, urlErr}
	}
	if err != nil {
		return err
	}
	defer res.Body.Close()

	switch {
	case res.StatusCode == http.StatusUnauthorized && c.token != "":
		return ErrUnauthorized
	case res.StatusCode == http.StatusTooManyRequests:
		return ErrTooManyRequests
	case res.StatusCode == http.StatusPreconditionFailed:
		return syncer.ErrConflict
	case res.StatusCode == http.StatusGone:
		return syncer.ErrUnknownCursor
	case res.StatusCode >= 300:
		var e Error
		if err := json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&e); err != nil || e.Error == "" {
			return fmt.Errorf("the server responded with %s", res.Status)
		}
		if res.StatusCode == http.StatusNotFound {
			return notFoundError(e.Error)
		}
		return errors.New(e.Error)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(res.Body).Decode(out); err != nil {
		return fmt.Errorf("reading the server's response: %w", err)
	}
	return nil
}

// UnreachableError is a [*url.Error] that says which server it's about, without
// the rest of the request.
type UnreachableError struct {
	Server string
	Err    *url.Error
}

func (e *UnreachableError) Error() string {
	dnsErr, isDNS := errors.AsType[*net.DNSError](e.Err)
	switch {
	case e.Err.Timeout():
		return e.Server + " took too long to respond, try again later"
	case isDNS && dnsErr.IsNotFound:
		return fmt.Sprintf("can't find %s, check the address and your internet connection", e.Server)
	case errors.Is(e.Err, connectionRefused):
		return fmt.Sprintf("can't connect to %s, check that the server is running", e.Server)
	}
	// Such as an invalid certificate, or a network that's unreachable.
	return fmt.Sprintf("can't connect to %s: %v", e.Server, e.Err.Err)
}

func (e *UnreachableError) Unwrap() error { return e.Err }
