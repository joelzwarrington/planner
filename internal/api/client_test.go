package api

import (
	"context"
	"errors"
	"net"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestUnreachable(t *testing.T) {
	s := httptest.NewServer(nil)
	s.Close()
	_, err := NewClient(s.URL, "").Spaces(t.Context())
	want := "can't connect to " + s.URL + ", check that the server is running"
	if err == nil || err.Error() != want {
		t.Errorf("got error %v, want %s", err, want)
	}
	// Others use this to tell that it's offline.
	if _, ok := errors.AsType[*url.Error](err); !ok {
		t.Errorf("got a %T without a *url.Error", err)
	}
}

func TestUnreachableError(t *testing.T) {
	const server = "https://planner.example.com"
	for _, tt := range []struct {
		name string
		err  error
		want string
	}{
		{"timeout", context.DeadlineExceeded, server + " took too long to respond, try again later"},
		{"unknown host", &net.DNSError{IsNotFound: true}, "can't find " + server + ", check the address and your internet connection"},
		{"other", errors.New("bad certificate"), "can't connect to " + server + ": bad certificate"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := &UnreachableError{server, &url.Error{Op: "Get", URL: server + "/api/spaces", Err: tt.err}}
			if got := err.Error(); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
