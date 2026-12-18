package journal

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// Run the real writer in a subprocess. The board lives in the parent and
// retains its charge ledger across the client's abrupt death.
func TestCrashRecovery(t *testing.T) {
	if stage := os.Getenv("JOURNAL_CRASH_STAGE"); stage != "" {
		j := openTest(t)
		in := console
		if os.Getenv("JOURNAL_GAME") == "structured" {
			in = order
		}
		kill := func() {
			if err := syscall.Kill(os.Getpid(), syscall.SIGKILL); err != nil {
				t.Fatal(err)
			}
		}
		err := j.Dispatch(t.Context(), in, func(ctx context.Context, got Intent) (Outcome, error) {
			if stage == "before_dispatch" {
				kill()
			}
			out, err := post(ctx, os.Getenv("JOURNAL_URL"), got)
			if (stage == "lost_ack" && err != nil) || (stage == "before_receipt" && err == nil && out == Applied) {
				kill()
			}
			return out, err
		})
		t.Fatalf("failed to interrupt client: %v", err)
	}
	for kind, in := range map[string]Intent{"console": console, "structured": order} {
		for _, stage := range []string{"before_dispatch", "lost_ack", "before_receipt"} {
			t.Run(kind+"/"+stage, func(t *testing.T) {
				isolate(t)
				var mu sync.Mutex
				charges := 0
				attempts := 0
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					mu.Lock()
					defer mu.Unlock()
					if other, err := Open(target); !errors.Is(err, ErrBusy) {
						if other != nil {
							other.Close()
						}
						t.Errorf("concurrent writer: %v", err)
					}
					body, err := io.ReadAll(r.Body)
					if err != nil || r.URL.Path != "/"+in.Tool || string(body) != in.Args {
						t.Error("request changed")
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					// Model documented server-side deduplication on identical requests.
					attempts++
					if attempts == 1 {
						charges++
						if stage == "lost_ack" {
							panic(http.ErrAbortHandler)
						}
					}
					w.WriteHeader(http.StatusNoContent)
				}))
				defer server.Close()
				ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
				defer cancel()
				child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCrashRecovery$")
				child.Env = append(os.Environ(), "JOURNAL_GAME="+kind, "JOURNAL_CRASH_STAGE="+stage, "JOURNAL_URL="+server.URL)
				log, err := child.CombinedOutput()
				if ctx.Err() != nil || err == nil || child.ProcessState == nil || child.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
					t.Fatalf("wanted SIGKILL: %v %s", err, log)
				}
				j := openTest(t)
				if got, ok := j.Pending(); !ok || got != in {
					t.Fatal("lost original proposal")
				}
				if err := j.Dispatch(ctx, order, noSend(t)); !errors.Is(err, ErrPending) {
					t.Fatal("allowed new action", err)
				}
				check := func(_ context.Context, got Intent) (Outcome, error) {
					if got != in {
						t.Fatal("different proposal")
					}
					return Retry, nil
				}
				if err := j.Recover(ctx, check, func(ctx context.Context, got Intent) (Outcome, error) { return post(ctx, server.URL, got) }); err != nil {
					t.Fatal(err)
				}
				if err := j.Close(); err != nil {
					t.Fatal(err)
				}
				resumed := openTest(t)
				if err := resumed.Recover(ctx, check, noSend(t)); err != nil {
					t.Fatal(err)
				}
				started, receipts := resumed.Status()
				if !started.IsZero() || len(receipts) != 1 || receipts[0].Outcome != Applied {
					t.Fatal("missing receipt")
				}
				mu.Lock()
				defer mu.Unlock()
				want := 2
				if stage == "before_dispatch" {
					want = 1
				}
				if attempts != want || charges != 1 {
					t.Fatalf("attempts %d, charges %d", attempts, charges)
				}
			})
		}
	}
}

func post(ctx context.Context, url string, in Intent) (Outcome, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url+"/"+in.Tool, strings.NewReader(in.Args))
	if err != nil {
		return Unknown, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return Unknown, err
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		return Unknown, errors.New("unexpected response")
	}
	return Applied, nil
}
