package structured

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"afterbaud-companion/internal/journal"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/policy"
)

type fixture struct {
	t                   *testing.T
	run                 *policy.Run
	log                 *journal.Journal
	opts                Options
	schema              map[string]string
	write               bool
	turns, reads        int
	revision, character string
	sent                []journal.Intent
	respond             func(context.Context, string, string) (string, error)
}

func setup(t *testing.T, limit int) *fixture {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	task := policy.Task{Target: policy.Target{Board: "b", Account: "a", Game: "game", Character: "c"}, Allowed: policy.Observe | policy.Play, Mode: policy.Autonomous, Limits: policy.Limits{Duration: time.Minute, Turns: limit}}
	log, err := journal.Open(task.Target)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { log.Close() })
	run, err := policy.New(task, task.Allowed, func(context.Context) (policy.Authority, error) {
		return policy.Authority{Target: task.Target, Allowed: task.Allowed, Mode: task.Mode, Read: true, Write: true}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, run: run, log: log, turns: 10, write: true, character: "c", revision: "a", schema: map[string]string{
		"look": `{"type":"object"}`,
		"scan": `{"type":"object","properties":{"expected_revision":{"type":"string"},"action_id":{"type":"string"}},"required":["action_id","expected_revision"]}`,
	}}
	f.opts = Options{Read: "look", MaxSteps: 4, Tools: map[string]Tool{
		"look": {Kind: Free},
		"scan": {Kind: Paid, Fields: map[string]string{"action_id": "string", "expected_revision": "string"}, ID: "action_id", ReplayFor: time.Minute, Ack: ack},
	}, Decode: func(raw json.RawMessage) (State, error) {
		var v struct {
			Character, Revision string
			Turns               *int
		}
		err := json.Unmarshal(raw, &v)
		return State{Character: v.Character, Revision: v.Revision, Turns: v.Turns}, err
	}, Decide: func(_ context.Context, s State) Decision {
		if s.LastTool != "" {
			return Decision{Stop: true}
		}
		return Decision{Tool: "scan", Op: price(1)}
	}}
	return f
}

func price(n int) policy.Operation { return policy.Operation{Cost: policy.Cost{Known: true, Turns: n}} }
func ack(_ journal.Intent, raw json.RawMessage) journal.Outcome {
	switch string(raw) {
	case `{"ok":true}`:
		return journal.Applied
	case `{"stale":true}`:
		return journal.Stale
	}
	return journal.Unknown
}
func (f *fixture) Identity() (string, string) { return "b", "a" }
func (f *fixture) RefreshGrant(context.Context, string) (bool, bool, error) {
	return true, f.write, nil
}
func (f *fixture) GameSchema(_, tool string) json.RawMessage { return json.RawMessage(f.schema[tool]) }
func (f *fixture) StructuredCall(ctx context.Context, game, tool string, args json.RawMessage, out any) error {
	if ctx.Err() != nil || game != "game" {
		f.t.Fatal("wrong target or expired call")
	}
	if tool == "look" {
		f.reads++
		return json.Unmarshal(fmt.Appendf(nil, `{"character":%q,"revision":%q,"turns":%d}`, f.character, f.revision, f.turns), out)
	}
	if k := f.opts.Tools[tool].Kind; k != Free && k != Wait {
		in, ok := f.log.Pending()
		if !ok || in.Tool != tool || in.Args != string(args) {
			f.t.Fatal("missing journal intent")
		}
		f.sent = append(f.sent, in)
	}
	if f.respond == nil {
		f.t.Fatalf("unexpected %s call", tool)
	}
	raw, err := f.respond(ctx, tool, string(args))
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), out)
}
func (f *fixture) play() Result { return Play(f.t.Context(), f, f.run, f.log, f.opts) }

func TestLostPaidScan(t *testing.T) {
	f := setup(t, 2)
	f.respond = func(_ context.Context, _ string, args string) (string, error) {
		if !strings.Contains(args, `"expected_revision":"a"`) {
			t.Fatal(args)
		}
		if len(f.sent) == 1 {
			f.turns--
			f.revision = "b"
			return "", errors.New("private")
		}
		return `{"ok":true}`, nil
	}
	r := f.play()
	if r.Reason != Completed || r.Pending || len(f.sent) != 2 || f.sent[0] != f.sent[1] || f.sent[0].Replay != journal.Structured ||
		r.TurnsUsed != 1 || r.Turns == nil || *r.Turns != 9 {
		t.Fatal(r, f.sent)
	}
	// One charge, two attempts reserved. No third send in this run.
	if r := f.play(); r.Reason != Denied || len(f.sent) != 2 {
		t.Fatal(r)
	}
}

func TestUncertainOrdersBlockWrites(t *testing.T) {
	for _, kind := range []string{"never", "expired", "replay refused", "too expensive", "grant lost", "malformed receipt"} {
		t.Run(kind, func(t *testing.T) {
			budget := 2
			if kind == "too expensive" {
				budget = 1
			}
			f := setup(t, budget)
			s := f.opts.Tools["scan"]
			switch kind {
			case "never":
				s.ReplayFor = 0
			case "expired":
				s.ReplayFor = time.Nanosecond
			}
			f.opts.Tools["scan"] = s
			f.respond = func(context.Context, string, string) (string, error) {
				if kind == "grant lost" {
					f.write = false
				}
				if kind == "malformed receipt" {
					return "{}", nil
				}
				if len(f.sent) == 2 {
					return "", link.ErrDeclined
				}
				return "", errors.New("secret details")
			}
			count := 1
			if kind == "replay refused" {
				count = 2
			}
			if r := f.play(); r.Reason != Pending || r.Turns != nil || len(f.sent) != count {
				t.Fatal(r, f.sent)
			}
			f.write = true
			if r := f.play(); !r.Pending || len(f.sent) != count {
				t.Fatal(r)
			}
			f.opts.Reconcile = func(_ context.Context, in journal.Intent) (journal.Outcome, error) {
				if in != f.sent[0] {
					t.Fatal("different intent")
				}
				return journal.Applied, nil
			}
			if r := f.play(); r.Pending || r.Reason == Completed || len(f.sent) != count {
				t.Fatal(r)
			}
		})
	}
}

func TestStaleReconsideration(t *testing.T) {
	f := setup(t, 2)
	decisions := 0
	f.opts.Decide = func(_ context.Context, s State) Decision {
		decisions++
		switch decisions {
		case 1:
			f.revision = "b"
		case 2, 3:
			if !s.Stale || s.Revision != f.revision {
				t.Fatal(s)
			}
		default:
			return Decision{Stop: true}
		}
		return Decision{Tool: "scan", Op: price(1)}
	}
	f.respond = func(context.Context, string, string) (string, error) {
		if len(f.sent) == 1 {
			f.revision = "c"
			return `{"stale":true}`, nil
		}
		f.turns--
		return `{"ok":true}`, nil
	}
	r := f.play()
	if r.Reason != Completed || r.TurnsUsed != 1 || len(f.sent) != 2 {
		t.Fatal(r, f.sent)
	}
	var prev string
	for i, rev := range []string{"b", "c"} {
		var args map[string]string
		if json.Unmarshal([]byte(f.sent[i].Args), &args) != nil || args["expected_revision"] != rev || args["action_id"] == "" || prev == args["action_id"] {
			t.Fatal(args)
		}
		prev = args["action_id"]
	}
	_, receipts := f.log.Status()
	if receipts[0].Outcome != journal.Stale {
		t.Fatal(receipts)
	}
}

func TestRejectedBeforeSending(t *testing.T) {
	for _, kind := range []string{"unknown", "schema drift", "during planning", "character", "revoked", "zero price", "no budget", "no turns", "injected id", "unknown tool"} {
		t.Run(kind, func(t *testing.T) {
			f := setup(t, 1)
			s := f.opts.Tools["scan"]
			d := Decision{Tool: "scan", Op: price(1)}
			switch kind {
			case "unknown":
				s.Kind = 0
			case "schema drift":
				f.schema["scan"] = strings.Replace(f.schema["scan"], "string", "integer", 1)
			case "character":
				f.character = "other"
			case "revoked":
				f.write = false
			case "zero price":
				d.Op = price(0)
			case "no budget":
				d.Op = price(2)
			case "no turns":
				f.turns = 0
			case "injected id":
				d.Args = map[string]any{"action_id": "old"}
			case "unknown tool":
				d.Tool = "announce"
			}
			f.opts.Tools["scan"] = s
			f.opts.Decide = func(context.Context, State) Decision {
				if kind == "during planning" {
					f.schema["scan"] = ""
				}
				return d
			}
			if r := f.play(); r.Reason == Completed || r.Pending || len(f.sent) != 0 {
				t.Fatal(r)
			}
		})
	}
}

func TestWaitCoalescesContiguousHistoryOnly(t *testing.T) {
	f := setup(t, 0)
	f.write = false
	f.schema["wait"] = `{"type":"object","properties":{"since":{"type":"string"},"timeout_ms":{"type":"integer"}}}`
	f.opts.Tools["wait"] = Tool{Kind: Wait, Fields: map[string]string{"since": "string", "timeout_ms": "integer"}}
	f.opts.Merge = func(view, delta json.RawMessage) (json.RawMessage, bool) {
		if !strings.Contains(string(view), `"revision":"a"`) || !strings.Contains(string(delta), `"base":"a"`) {
			t.Fatal("bad base")
		}
		return json.RawMessage(`{"revision":"b","character":"c","turns":10}`), true
	}
	f.opts.Decide = func(_ context.Context, s State) Decision {
		if s.Revision == "c" {
			return Decision{Stop: true}
		}
		return Decision{Tool: "wait"}
	}
	waits := 0
	f.respond = func(ctx context.Context, tool, args string) (string, error) {
		deadline, ok := ctx.Deadline()
		if tool != "wait" || !ok || time.Until(deadline) > 6*time.Second || !strings.Contains(args, `"timeout_ms":5000`) {
			t.Fatal(args)
		}
		waits++
		if waits == 1 {
			return `{"base":"a","revision":"b"}`, nil
		}
		if !strings.Contains(args, `"since":"b"`) {
			t.Fatal(args)
		}
		f.revision = "c"
		return `{"base":"earlier","revision":"a"}`, nil
	}
	if r := f.play(); r.Reason != Completed || f.reads != 2 || waits != 2 || r.TurnsUsed != 0 {
		t.Fatal(r, f.reads)
	}
}
