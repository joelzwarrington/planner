// Package servertest has a browser with passkeys, to test plannerd with.
package servertest

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
)

// Passkey is a simulated passkey.
type Passkey struct {
	ID   []byte
	key  *ecdsa.PrivateKey
	user []byte
	uses uint32
}

// Browser has its own cookies and passkeys.
type Browser struct {
	Passkeys []*Passkey
	Origin   string // that passkeys are made for and used on
	// Unverified makes passkeys not check who the user is.
	Unverified bool

	url    string
	client http.Client
}

type transport struct{ to *url.URL }

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Host = r.URL.Host
	r.URL.Scheme, r.URL.Host = t.to.Scheme, t.to.Host
	return http.DefaultTransport.RoundTrip(r)
}

// NewBrowser returns a browser for the server with a public URL, which can be
// reached at an address.
func NewBrowser(t testing.TB, publicURL, address string) *Browser {
	t.Helper()
	to, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &Browser{
		Origin: publicURL,
		url:    publicURL,
		client: http.Client{Jar: jar, Transport: transport{to}},
	}
}

// Response is what a server responded with, after redirects.
type Response struct {
	Status int
	Path   string // with the query
	Header http.Header
	Body   string
}

// Do makes a request with a form or JSON body, or neither.
func (b *Browser) Do(ctx context.Context, method, path string, body any) (Response, error) {
	var r io.Reader
	contentType := "application/json"
	switch body := body.(type) {
	case nil:
	case url.Values:
		r, contentType = strings.NewReader(body.Encode()), "application/x-www-form-urlencoded"
	default:
		data, err := json.Marshal(body)
		if err != nil {
			return Response{}, err
		}
		r = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, b.url+path, r)
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Version/26.0 Safari/605.1.15")
	res, err := b.client.Do(req)
	if err != nil {
		return Response{}, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	return Response{res.StatusCode, res.Request.URL.RequestURI(), res.Header, string(data)}, err
}

func (b *Browser) post(ctx context.Context, path string, body, out any) error {
	if body == nil {
		body = struct{}{}
	}
	res, err := b.Do(ctx, http.MethodPost, path, body)
	if err != nil {
		return err
	}
	if res.Status >= 300 {
		var e struct{ Error string }
		json.Unmarshal([]byte(res.Body), &e)
		return errors.New(e.Error)
	}
	if out == nil || res.Status == http.StatusNoContent {
		return nil
	}
	return json.Unmarshal([]byte(res.Body), out)
}

type encoded []byte

func (e encoded) MarshalText() ([]byte, error) {
	return []byte(base64.RawURLEncoding.EncodeToString(e)), nil
}

func (e *encoded) UnmarshalText(text []byte) (err error) {
	*e, err = base64.RawURLEncoding.DecodeString(string(text))
	return err
}

type options struct {
	PublicKey struct {
		Challenge string
		RP        struct{ ID string }
		RPID      string
		User      struct{ ID encoded }

		AllowCredentials, ExcludeCredentials []struct{ ID encoded }
	}
}

func (b *Browser) clientData(kind, challenge string) encoded {
	data, _ := json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": b.Origin, "crossOrigin": false})
	return data
}

func (b *Browser) authData(rpID string, flags byte, uses uint32) []byte {
	const present, verified = 1 << 0, 1 << 2
	flags |= present
	if !b.Unverified {
		flags |= verified
	}
	hash := sha256.Sum256([]byte(rpID))
	return binary.BigEndian.AppendUint32(append(hash[:], flags), uses)
}

// Create creates a passkey, with the requests that start with a path.
func (b *Browser) Create(ctx context.Context, path string, body any) error {
	var o options
	if err := b.post(ctx, path+"/begin", body, &o); err != nil {
		return err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	point, err := key.PublicKey.Bytes() // 4, x, y
	if err != nil {
		return err
	}
	p := &Passkey{ID: []byte(rand.Text()), key: key, user: o.PublicKey.User.ID}
	public, err := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: point[1:33], -3: point[33:]})
	if err != nil {
		return err
	}
	const hasCredential = 1 << 6
	authData := b.authData(o.PublicKey.RP.ID, hasCredential, 0)
	authData = append(authData, make([]byte, 16)...)
	authData = binary.BigEndian.AppendUint16(authData, uint16(len(p.ID)))
	authData = append(append(authData, p.ID...), public...)
	attestation, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": authData})
	if err != nil {
		return err
	}
	if err := b.post(ctx, path+"/finish", map[string]any{
		"id": encoded(p.ID), "rawId": encoded(p.ID), "type": "public-key",
		"clientExtensionResults": map[string]any{},
		"response": map[string]any{
			"clientDataJSON":    b.clientData("webauthn.create", o.PublicKey.Challenge),
			"attestationObject": encoded(attestation),
		},
	}, nil); err != nil {
		return err
	}
	b.Passkeys = append(b.Passkeys, p)
	return nil
}

// Assertion uses a passkey and returns the request that would finish that, or nil
// if the server didn't ask for one.
func (b *Browser) Assertion(ctx context.Context, path string, p *Passkey) (any, error) {
	var o options
	if err := b.post(ctx, path+"/begin", nil, &o); err != nil || o.PublicKey.Challenge == "" {
		return nil, err
	}
	p.uses++
	authData := b.authData(o.PublicKey.RPID, 0, p.uses)
	clientData := b.clientData("webauthn.get", o.PublicKey.Challenge)
	clientHash := sha256.Sum256(clientData)
	hash := sha256.Sum256(append(bytes.Clone(authData), clientHash[:]...))
	signature, err := ecdsa.SignASN1(rand.Reader, p.key, hash[:])
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id": encoded(p.ID), "rawId": encoded(p.ID), "type": "public-key",
		"clientExtensionResults": map[string]any{},
		"response": map[string]any{
			"clientDataJSON":    clientData,
			"authenticatorData": encoded(authData),
			"signature":         encoded(signature),
			"userHandle":        encoded(p.user),
		},
	}, nil
}

// Finish sends the result of Assertion.
func (b *Browser) Finish(ctx context.Context, path string, assertion any) error {
	if assertion == nil {
		return nil
	}
	return b.post(ctx, path+"/finish", assertion, nil)
}

// Use uses a passkey to sign in ("/login") or to verify the user ("/verify").
func (b *Browser) Use(ctx context.Context, path string, p *Passkey) error {
	assertion, err := b.Assertion(ctx, path, p)
	if err != nil {
		return err
	}
	return b.Finish(ctx, path, assertion)
}

// SignUp creates an account.
func (b *Browser) SignUp(ctx context.Context, name, code string) error {
	return b.Create(ctx, "/register", map[string]string{"name": name, "code": code})
}

// Approve approves a computer.
func (b *Browser) Approve(ctx context.Context, code string) error {
	res, err := b.Do(ctx, http.MethodPost, "/approve", url.Values{"code": {code}, "decision": {"approve"}})
	if err == nil && res.Status != http.StatusOK {
		err = fmt.Errorf("approving %s: got status %d", code, res.Status)
	}
	return err
}
