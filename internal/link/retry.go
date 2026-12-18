package link

import (
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	"afterbaud-companion/internal/ledger"
)

// MCP hides response headers behind the session API. Observe the HTTP
// response before that boundary, including during discovery and shutdown.
type retryGate struct{ until atomic.Int64 }

func (g *retryGate) delay() time.Duration {
	return time.Until(time.Unix(0, g.until.Load()))
}

type limitedTransport struct {
	http.RoundTripper
	gate  *retryGate
	board string
}

// The private helper and Night Shift share one local request slot across
// profiles for this board, even when all three advertised caps are one.
type slotBody struct {
	io.ReadCloser
	slot *os.File
}

func (b slotBody) Close() error {
	defer b.slot.Close()
	return b.ReadCloser.Close()
}

func (t limitedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.gate.delay() > 0 {
		return nil, errors.New("board requested backoff")
	}
	var slot *os.File
	var err error
	// A transport without a player board only observes Retry-After.
	for t.board != "" {
		slot, err = ledger.Open("request", t.board)
		if !errors.Is(err, ledger.ErrBusy) {
			break
		}
		select {
		case <-req.Context().Done():
			return nil, req.Context().Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err != nil {
		return nil, err
	}
	res, err := t.RoundTripper.RoundTrip(req)
	if slot != nil {
		if err != nil {
			slot.Close()
		} else {
			res.Body = slotBody{res.Body, slot}
		}
	}
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 400 {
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
