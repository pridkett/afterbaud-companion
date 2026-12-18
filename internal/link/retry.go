package link

import (
	"errors"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"
)

// MCP hides response headers behind the session API. Observe the HTTP
// response before that boundary, including during discovery and shutdown.
type retryGate struct{ until atomic.Int64 }

func (g *retryGate) delay() time.Duration {
	return time.Until(time.Unix(0, g.until.Load()))
}

type limitedTransport struct {
	http.RoundTripper
	gate *retryGate
}

func (t limitedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.gate.delay() > 0 {
		return nil, errors.New("board requested backoff")
	}
	res, err := t.RoundTripper.RoundTrip(req)
	if err == nil && res.StatusCode >= 400 {
		value := res.Header.Get("Retry-After")
		until, _ := http.ParseTime(value)
		if seconds, e := strconv.ParseUint(value, 10, 32); e == nil {
			until = time.Now().Add(time.Duration(seconds) * time.Second)
		}
		if until.After(time.Now()) {
			t.gate.until.Store(until.UnixNano())
		}
	}
	return res, err
}
