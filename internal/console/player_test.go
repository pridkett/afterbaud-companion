package console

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

var free = policy.Operation{Cost: policy.Cost{Known: true}}

type fixture struct {
	t                  *testing.T
	run                *policy.Run
	log                *journal.Journal
	schemas            map[string]string
	writable, register bool
	seats              link.Seats
	calls              []string
	inputs             []string
	respond            func(Frame, int, string) (Frame, error)
	openErr, closeErr  error
}

func setup(t *testing.T, allowed policy.Actions) *fixture {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	task := policy.Task{Target: policy.Target{Board: "board", Account: "acct", Game: "arena", Character: "fighter"}, Mode: policy.Autonomous, Allowed: allowed, Limits: policy.Limits{Duration: time.Minute, Turns: 2}}
	j, err := journal.Open(task.Target)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { j.Close() })
	run, err := policy.New(task, allowed, func(context.Context) (policy.Authority, error) {
		return policy.Authority{Target: task.Target, Mode: task.Mode, Allowed: allowed, Read: true, Write: true}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, log: j, run: run, writable: true, schemas: map[string]string{
		openTool:  `{"type":"object","properties":{"new_only":{"type":"boolean"},"existing_only":{"type":"boolean"},"compact":{"type":"boolean"}}}`,
		inputTool: `{"type":"object","properties":{"keys":{"type":"string"},"session":{"type":"string"},"step":{"type":"integer"},"expect_prompt":{"type":"string"},"compact":{"type":"boolean"}},"required":["step","keys","session"]}`,
		closeTool: `{"type":"object","properties":{"session":{"type":"string"},"compact":{"type":"boolean"}}}`,
	}}
}

func (*fixture) Identity() (string, string) { return "board", "acct" }
func (b *fixture) RefreshGrant(context.Context, string) (bool, bool, error) {
	return true, b.writable, nil
}
func (b *fixture) Presence(context.Context, string) (link.Seats, error) { return b.seats, nil }
func (b *fixture) GameSchema(game, tool string) json.RawMessage {
	return json.RawMessage(b.schemas[tool])
}

func (b *fixture) ConsoleCall(ctx context.Context, game, tool string, raw json.RawMessage, out any) error {
	intent, ok := b.log.Pending()
	if !ok || intent.Args != string(raw) || intent.Tool != tool || game != "arena" || ctx.Err() != nil {
		b.t.Fatal("unguarded call")
	}
	b.calls = append(b.calls, tool)
	var args struct {
		ExistingOnly  bool `json:"existing_only"`
		NewOnly       bool `json:"new_only"`
		Compact       bool
		Step          int
		Keys, Session string
		Prompt        string `json:"expect_prompt"`
	}
	if json.Unmarshal(raw, &args) != nil || !args.Compact || strings.Contains(string(raw), "kitty") {
		b.t.Fatal(string(raw))
	}
	f := Frame{Session: "private", Ready: true, Prompt: "town", Step: args.Step, Text: "private text", State: json.RawMessage(`{"turns":2}`)}
	if tool != openTool && args.Session != f.Session {
		b.t.Fatal("wrong owner")
	}
	var err error
	switch tool {
	case openTool:
		if !args.NewOnly || args.ExistingOnly == b.register {
			b.t.Fatal("unsafe open")
		}
		err = b.openErr
	case inputTool:
		if args.Step < 1 || args.Prompt == "" || intent.Replay != journal.Console {
			b.t.Fatal("missing guard")
		}
		b.inputs = append(b.inputs, string(raw))
		f, err = b.respond(f, args.Step, args.Prompt)
	case closeTool:
		f.Done, f.Ready = true, false
		err = b.closeErr
	default:
		b.t.Fatal("unexpected call")
	}
	if err == nil {
		b.seats.Console = !f.Done
	}
	*out.(*Frame) = f
	return err
}

func (b *fixture) play(ctx context.Context, decide func(context.Context, Frame) Decision) Result {
	return Play(ctx, b, b.run, b.log, Options{Open: free, MaxSteps: 8, Decide: decide})
}

func key(k string) Decision                  { return Decision{Keys: k, Op: free} }
func choose(context.Context, Frame) Decision { return key("A") }

func TestDroppedReplyAndMenuChange(t *testing.T) {
	b := setup(t, policy.Play)
	b.respond = func(f Frame, step int, prompt string) (Frame, error) {
		switch step {
		case 1:
			if prompt != "town" {
				t.Fatal(prompt)
			}
			if len(b.inputs) == 1 {
				return Frame{}, errors.New("private dropped response")
			}
			if b.inputs[1] != b.inputs[0] {
				t.Fatal("changed replay")
			}
			f.Prompt = "arena"
			f.Text = "private heading\nprivate full question"
		case 2:
			if prompt != "arena" {
				t.Fatal(prompt)
			}
			f.Ready, f.Done, f.Reason = false, true, "quit"
		default:
			t.Fatal(step)
		}
		return f, nil
	}
	result := b.play(t.Context(), func(ctx context.Context, f Frame) Decision {
		if f.Step == 0 {
			return key("A")
		}
		if f.Text != "private heading\nprivate full question" || string(f.State) != `{"turns":2}` {
			t.Fatal("prompt truncated")
		}
		n := 1
		return Decision{Keys: "Q", Op: free, Turns: &n}
	})
	_, receipts := b.log.Status()
	if !result.RecoveredInput || result.Reason != Completed || !result.Closed || result.Pending || result.Steps != 2 || result.Turns == nil || *result.Turns != 1 || len(receipts) != 3 || len(b.calls) != 4 {
		t.Fatal(result, b.calls, receipts)
	}
}

func TestStopAndRelease(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		inputs       int
	}{
		{"confirmation", Unexpected, 1}, {"refusal", Refused, 1}, {"repeated", Refused, 1}, {"combat", Unexpected, 1}, {"stale", Unexpected, 1}, {"cancel", Cancelled, 0}, {"human", Busy, 0}, {"policy", Denied, 0}, {"unknown cost", Denied, 0}, {"stack", Unexpected, 0}, {"explicit", Completed, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := setup(t, policy.Play)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			b.respond = func(f Frame, step int, prompt string) (Frame, error) {
				switch tc.name {
				case "confirmation":
					f.Text = "private town\nDelete character? (Y/N)"
				case "refusal":
					return Frame{}, link.ErrDeclined
				case "stale":
					f.Step--
					f.Prompt = "unexpected"
				case "combat":
					f.Prompt = "combat"
					f.UnconsumedKeys = "2\r"
					f.Round = json.RawMessage(`{"hit":1}`)
				}
				return f, nil
			}
			result := b.play(ctx, func(ctx context.Context, f Frame) Decision {
				switch tc.name {
				case "cancel":
					cancel()
				case "human":
					b.seats.Terminal = true
				case "policy":
					d := key("P")
					d.Op.Action = policy.PvP
					return d
				case "unknown cost":
					return Decision{Keys: "A"}
				case "stack":
					return key("AA")
				case "confirmation":
					if strings.Contains(f.Text, "Delete") {
						return Decision{}
					}
				case "combat":
					return key("12\r")
				case "explicit":
					return Decision{Stop: true}
				}
				return key("A")
			})
			if tc.name == "combat" && result.Unconsumed != 2 {
				t.Fatal("discarded keys unaccounted for", result)
			}
			if result.Reason != tc.reason || !result.Closed || result.Pending || len(b.inputs) != tc.inputs || len(b.calls) != 2+tc.inputs || b.calls[len(b.calls)-1] != closeTool || strings.Contains(fmt.Sprint(result), "private") {
				t.Fatal(result, b.calls)
			}
		})
	}
}

func TestPreflight(t *testing.T) {
	for _, name := range []string{"console", "terminal", "read only", "registration", "old worker", "old game", "no guard", "no close", "new requirement"} {
		t.Run(name, func(t *testing.T) {
			b := setup(t, policy.Play)
			op := free
			switch name {
			case "console":
				b.seats.Console = true
			case "terminal":
				b.seats.Terminal = true
			case "read only":
				b.writable = false
			case "registration":
				op.Action = policy.Register
			case "old worker":
				b.schemas[openTool] = strings.ReplaceAll(b.schemas[openTool], "new_only", "other")
			case "old game":
				b.schemas[openTool] = strings.ReplaceAll(b.schemas[openTool], "existing_only", "other")
			case "no guard":
				b.schemas[inputTool] = strings.ReplaceAll(b.schemas[inputTool], "expect_prompt", "other")
			case "no close":
				delete(b.schemas, closeTool)
			case "new requirement":
				b.schemas[closeTool] = strings.Replace(b.schemas[closeTool], "{", `{"required":["secret"],`, 1)
			}
			r := Play(t.Context(), b, b.run, b.log, Options{Open: op, MaxSteps: 1, Decide: choose})
			if len(b.calls) > 0 || r.Pending || r.Reason == Completed || (b.seats.Console || b.seats.Terminal) && r.RetryAfter == 0 {
				t.Fatal(r, b.calls)
			}
		})
	}
}

func TestUnresolvedWrite(t *testing.T) {
	for _, name := range []string{"lost open", "lost close", "lost seat", "changed session", "lost grant", "refused replay", "two drops"} {
		t.Run(name, func(t *testing.T) {
			b := setup(t, policy.Play)
			dropped := errors.New("private response missing")
			if name == "lost open" {
				b.openErr = dropped
			}
			if name == "lost close" {
				b.closeErr = dropped
			}
			b.respond = func(f Frame, step int, prompt string) (Frame, error) {
				switch name {
				case "lost grant":
					b.writable = false
				case "lost seat":
					b.seats.Console = false
				case "changed session":
					f.Session = "somebody else"
					return f, nil
				case "refused replay":
					if len(b.inputs) > 1 {
						return Frame{}, link.ErrDeclined
					}
				}
				return Frame{}, dropped
			}
			r := b.play(t.Context(), func(context.Context, Frame) Decision {
				if name == "lost close" {
					return Decision{Stop: true}
				}
				return key("A")
			})
			n := len(b.calls)
			want := 2
			switch name {
			case "lost open":
				want = 1
			case "refused replay", "two drops":
				want = 3
			}
			if !r.Pending || r.Closed || n != want || strings.Contains(fmt.Sprint(r), "private") {
				t.Fatal(r, b.calls)
			}
			if again := b.play(t.Context(), choose); !again.Pending || len(b.calls) != n {
				t.Fatal("sent while unresolved", again, b.calls)
			}
		})
	}
}

func TestRegistrationAndStepLimit(t *testing.T) {
	b := setup(t, policy.Play|policy.Register)
	b.register = true
	b.schemas[openTool] = strings.ReplaceAll(b.schemas[openTool], "existing_only", "other")
	b.respond = func(f Frame, step int, prompt string) (Frame, error) {
		f.Prompt = "arena"
		return f, nil
	}
	opts := Options{MaxSteps: 1, Open: free, Decide: choose}
	opts.Open.Action = policy.Register
	r := Play(t.Context(), b, b.run, b.log, opts)
	if !r.Closed || r.Reason != "step limit" || r.Steps != 1 || len(b.inputs) != 1 {
		t.Fatal(r, b.calls)
	}
}

func TestPollAcceptedInput(t *testing.T) {
	b := setup(t, policy.Play)
	b.respond = func(f Frame, step int, prompt string) (Frame, error) {
		if len(b.inputs) == 1 {
			return Frame{Session: f.Session, Step: step}, nil
		}
		f.Prompt = "arena"
		return f, nil
	}
	r := b.play(t.Context(), func(ctx context.Context, f Frame) Decision {
		if f.Prompt == "town" {
			return key("A")
		}
		return Decision{Stop: true}
	})
	if !r.Closed || r.Steps != 1 || r.Pending || len(b.inputs) != 2 || b.inputs[0] != b.inputs[1] {
		t.Fatal(r, b.calls)
	}
}

func TestReserveExhaustedDuringPlay(t *testing.T) {
	for _, revoked := range []bool{false, true} {
		t.Run(fmt.Sprintf("revoked=%t", revoked), func(t *testing.T) {
			b := setup(t, policy.Play)
			hp := 10
			task := policy.Task{Target: b.run.Target(), Mode: policy.Autonomous, Allowed: policy.Play,
				Limits: policy.Limits{Duration: time.Minute, MinHealth: 5}}
			run, err := policy.New(task, policy.Play, func(context.Context) (policy.Authority, error) {
				return policy.Authority{Target: task.Target, Mode: task.Mode, Allowed: task.Allowed, Read: true, Write: true, Health: &hp}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			b.run = run
			r := b.play(t.Context(), func(context.Context, Frame) Decision {
				hp = 4
				b.writable = !revoked
				return key("A")
			})
			if r.Reason != Denied || r.Closed == revoked || len(b.inputs) != 0 || len(b.calls) > 2 {
				t.Fatal(r, b.calls)
			}
		})
	}
}
