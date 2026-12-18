package link

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func TestHelperAndNightShareBoardSlot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if count.Add(1) == 2 {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}))
	defer server.Close()
	helper := limitedTransport{http.DefaultTransport, &retryGate{}, "board"}
	night := limitedTransport{http.DefaultTransport, &retryGate{}, "board"}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, nil)
	first, err := helper.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	_, err = night.RoundTrip(req.WithContext(ctx))
	first.Body.Close()
	if !errors.Is(err, context.DeadlineExceeded) || count.Load() != 1 {
		t.Fatal("exceeded the board limit", err)
	}
	second, err := night.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	second.Body.Close()
	if _, err := night.RoundTrip(req); err == nil || count.Load() != 2 {
		t.Fatal("ignored Retry-After")
	}
}

func TestRetryWithoutPlayerStorage(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	transport := limitedTransport{RoundTripper: http.DefaultTransport, gate: &retryGate{}}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, nil)
	res, err := transport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if transport.gate.delay() <= 0 {
		t.Fatal("missing backoff")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatal("created player storage")
	}
}
