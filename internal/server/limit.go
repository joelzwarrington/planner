package server

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// limiter limits how often each client can make requests.
type limiter struct {
	header string // with the client's IP address, if behind a proxy

	mu      sync.Mutex
	clients map[string]*limited
	swept   time.Time
}

type limited struct {
	*rate.Limiter
	seen time.Time
}

const (
	limitEvery = 3 * time.Second
	limitBurst = 20
)

func (l *limiter) allow(r *http.Request) bool {
	addr := l.clientAddr(r)
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	// A client that has been away for this long is back at the full burst.
	const idle = limitBurst * limitEvery
	if now.Sub(l.swept) > idle {
		for addr, c := range l.clients {
			if now.Sub(c.seen) > idle {
				delete(l.clients, addr)
			}
		}
		l.swept = now
	}
	c := l.clients[addr]
	if c == nil {
		c = &limited{Limiter: rate.NewLimiter(rate.Every(limitEvery), limitBurst)}
		l.clients[addr] = c
	}
	c.seen = now
	return c.Allow()
}

func (l *limiter) clientAddr(r *http.Request) string {
	addr := r.RemoteAddr
	if host, _, err := net.SplitHostPort(addr); err == nil {
		addr = host
	}
	if l.header != "" {
		// Only the last address was added by the proxy, others can be made up.
		if values := r.Header.Values(l.header); len(values) > 0 {
			list := strings.Split(values[len(values)-1], ",")
			if last := strings.TrimSpace(list[len(list)-1]); last != "" {
				addr = last
			}
		}
	}
	// A client usually has a whole IPv6 /64 network.
	if ip := net.ParseIP(addr); ip != nil && ip.To4() == nil {
		return ip.Mask(net.CIDRMask(64, 128)).String()
	}
	return addr
}
