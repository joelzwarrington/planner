package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"joelw.dev/planner/syncer"
)

// ErrUnauthorized means that the client isn't logged in.
var ErrUnauthorized = errors.New("not logged in")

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

// Challenge gets a challenge to log in with.
func (c *Client) Challenge(ctx context.Context) (Challenge, error) {
	var out Challenge
	err := c.do(ctx, http.MethodPost, "/api/challenge", nil, nil, &out)
	return out, err
}

// Login logs in.
func (c *Client) Login(ctx context.Context, req LoginRequest) (Login, error) {
	var out Login
	err := c.do(ctx, http.MethodPost, "/api/login", nil, req, &out)
	return out, err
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

// AddKey allows another key to log in to the user's account.
func (c *Client) AddKey(ctx context.Context, publicKey string) (Key, error) {
	var out Key
	err := c.do(ctx, http.MethodPost, "/api/keys", nil, KeyRequest{PublicKey: publicKey}, &out)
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
	if err != nil {
		return err
	}
	defer res.Body.Close()

	switch {
	case res.StatusCode == http.StatusUnauthorized && c.token != "":
		return ErrUnauthorized
	case res.StatusCode == http.StatusPreconditionFailed:
		return syncer.ErrConflict
	case res.StatusCode == http.StatusGone:
		return syncer.ErrUnknownCursor
	case res.StatusCode >= 300:
		var e Error
		if err := json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&e); err != nil || e.Error == "" {
			return fmt.Errorf("the server responded with %s", res.Status)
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
