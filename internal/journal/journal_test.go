package journal

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"afterbaud-companion/internal/policy"
)

var (
	target  = policy.Target{Board: "north", Account: "player1", Game: "pit", Character: "Fir"}
	console = Intent{Tool: "pit_console_input", Args: `{"session":"private-seat", "step":3, "keys":"q\n", "compact":true}`, Replay: Console}
	order   = Intent{Tool: "game_buy", Args: `{"action_id":"once", "qty":3, "revision":91}`, Replay: Structured}
)

func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
}

func openTest(t *testing.T) *Journal {
	t.Helper()
	j, err := Open(target)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { j.Close() })
	return j
}

func noSend(t *testing.T) Send {
	return func(context.Context, Intent) (Outcome, error) { t.Fatal("unexpected dispatch"); return Unknown, nil }
}

func outcome(out Outcome) Send {
	return func(context.Context, Intent) (Outcome, error) { return out, nil }
}

func TestUncertainOwnership(t *testing.T) {
	isolate(t)
	ctx := t.Context()
	j := openTest(t)
	if err := j.Dispatch(ctx, console, outcome(Unknown)); err != ErrPending {
		t.Fatal(err)
	}
	j.Close()
	j = openTest(t)
	// A human or another helper now occupies the seat. A different session
	// cannot prove our previous charge. No input or close is permissible.
	check := func(context.Context, Intent) (Outcome, error) { return Unknown, nil }
	closeSeat := Intent{Tool: "pit_close_console", Args: `{"session":"private-seat"}`}
	if err := j.Recover(ctx, check, noSend(t)); err != ErrPending {
		t.Fatal(err)
	}
	if err := j.Dispatch(ctx, closeSeat, noSend(t)); err != ErrPending {
		t.Fatal(err)
	}
	if err := j.Recover(ctx, Check(outcome(Applied)), noSend(t)); err != nil {
		t.Fatal(err)
	}
	if err := j.Dispatch(ctx, closeSeat, outcome(Unknown)); err != ErrPending {
		t.Fatal(err)
	}
	if err := j.Recover(ctx, Check(outcome(Retry)), noSend(t)); err != ErrPending {
		t.Fatal(err)
	}
	if err := j.Recover(ctx, Check(outcome(Rejected)), noSend(t)); err != ErrRejected {
		t.Fatal(err)
	}
}

func TestStaleAndSingleWriter(t *testing.T) {
	isolate(t)
	ctx := t.Context()
	j := openTest(t)
	if _, err := Open(target); err != ErrBusy {
		t.Fatal(err)
	}
	other := target
	other.Account = "player2"
	peer, err := Open(other)
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	if err := j.Dispatch(ctx, order, func(ctx context.Context, got Intent) (Outcome, error) {
		if got != order || j.Target() != target || j.Close() != ErrBusy || j.Dispatch(ctx, console, noSend(t)) != ErrBusy {
			t.Fatal("lost exclusive access")
		}
		return Stale, nil
	}); err != ErrStale {
		t.Fatal(err)
	}
	if err := j.Recover(ctx, nil, noSend(t)); err != nil {
		t.Fatal(err)
	}
	revised := order
	revised.Args = `{"action_id":"fresh","qty":1,"revision":92}`
	if err := j.Dispatch(ctx, revised, outcome(Applied)); err != nil {
		t.Fatal(err)
	}
	_, receipts := j.Status()
	if len(receipts) != 2 || receipts[0].Outcome != Stale || receipts[0].Digest == receipts[1].Digest {
		t.Fatal("missing replan")
	}
	if _, rs := peer.Status(); len(rs) != 0 {
		t.Fatal("receipts crossed identities")
	}
}

func TestPrivacyAndLimits(t *testing.T) {
	isolate(t)
	j := openTest(t)
	ctx := t.Context()
	for _, in := range []Intent{
		{Tool: "bad\nname", Args: "{}"},
		{Tool: "game", Args: `{"nested":[{"api_key":"credential"}]}`},
		{Tool: "game", Args: `{"auth":"Bearer secret"}`},
		{Tool: "game", Args: `{"action_id":"x","action_id":"y"}`, Replay: Structured},
		{Tool: "game", Args: `{"step":1,"keys":"s"}`, Replay: Console},
		{Tool: "game", Args: `{"amount":1}`, Replay: Structured},
		{Tool: "game", Args: "{}", Replay: 99},
		{Tool: "game", Args: "{}" + strings.Repeat(" ", 32<<10)},
	} {
		if err := j.Dispatch(ctx, in, noSend(t)); err != errInvalid {
			t.Fatal(err)
		}
	}
	for range history + 2 {
		if err := j.Dispatch(ctx, order, outcome(Applied)); err != nil {
			t.Fatal(err)
		}
	}
	err := j.Dispatch(ctx, console, func(context.Context, Intent) (Outcome, error) { return Applied, errors.New("private-credential") })
	if err != ErrPending {
		t.Fatal(err)
	}
	path := filepath.Join(j.dir.Name(), published)
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("unsafe journal mode")
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("private-credential")) || bytes.Contains(data, []byte("once")) {
		t.Fatal("sensitive data retained")
	}
	j.Close()
	j = openTest(t)
	started, receipts := j.Status()
	if started.IsZero() || len(receipts) != history {
		t.Fatal("lost pending or unbounded history")
	}
	j.Close()
	if err := os.WriteFile(path, data[:len(data)-1], 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(target); err == nil {
		t.Fatal("accepted torn journal")
	}
}

func TestPublicationFailureStopsWriter(t *testing.T) {
	isolate(t)
	j := openTest(t)
	ctx := t.Context()
	err := j.Dispatch(ctx, console, func(context.Context, Intent) (Outcome, error) {
		if err := os.WriteFile(filepath.Join(j.dir.Name(), ".actions.tmp"), []byte("partial"), 0600); err != nil {
			t.Fatal(err)
		}
		return Applied, nil
	})
	if !errors.Is(err, errUnavailable) || j.Dispatch(ctx, order, noSend(t)) != errUnavailable {
		t.Fatal("continued after failed receipt")
	}
	resumed := openTest(t)
	if in, ok := resumed.Pending(); !ok || in != console {
		t.Fatal("forgot uncertain action")
	}
}
