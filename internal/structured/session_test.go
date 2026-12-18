package structured

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"afterbaud-companion/internal/journal"
)

func TestOwnedSession(t *testing.T) {
	for _, scenario := range []string{"complete", "cancelled", "ambiguous owner", "missing close", "wrong ruler"} {
		t.Run(scenario, func(t *testing.T) {
			f := setup(t, 1)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f.schema["start_session"] = `{"type":"object","properties":{"ruler_id":{"type":"string"}}}`
			f.schema["end_session"] = `{"type":"object","properties":{"session_id":{"type":"string"}},"required":["session_id"]}`
			if scenario == "missing close" {
				delete(f.schema, "end_session")
			}
			f.schema["act"] = `{"type":"object","properties":{"session_id":{"type":"string"},"command_id":{"type":"string"},"expected_revision":{"type":"integer"}}}`
			f.opts.Tools["start_session"] = Tool{Kind: Open, Fields: map[string]string{"ruler_id": "string"}}
			f.opts.Tools["end_session"] = Tool{Kind: Close, Fields: map[string]string{"session_id": "string"}, Ack: ack}
			f.opts.Tools["act"] = Tool{Kind: Write, Fields: map[string]string{"command_id": "string", "expected_revision": "integer", "session_id": "string"}, ID: "command_id", Ack: ack}
			f.opts.Session = &Session{Open: "start_session", Close: "end_session", Field: "session_id", Args: map[string]any{"ruler_id": "c"}, Op: price(0),
				Acquire: func(raw json.RawMessage) (string, string) {
					if scenario == "ambiguous owner" {
						return "other", "foreign"
					}
					return "c", "private"
				}}
			if scenario == "wrong ruler" {
				f.opts.Session.Args["ruler_id"] = "other"
			}
			f.opts.Decode = func(raw json.RawMessage) (State, error) {
				return State{Character: "c", Revision: int64(9007199254740993), Turns: new(f.turns)}, nil
			}
			f.opts.Decide = func(_ context.Context, s State) Decision {
				if scenario == "cancelled" {
					cancel()
				}
				if s.LastTool == "act" {
					return Decision{Stop: true}
				}
				return Decision{Tool: "act", Op: price(1)}
			}
			f.respond = func(_ context.Context, tool, args string) (string, error) {
				if tool != "start_session" && !strings.Contains(args, `"session_id":"private"`) {
					t.Fatal(args)
				}
				if tool == "act" {
					if !strings.Contains(args, `"expected_revision":9007199254740993`) || !strings.Contains(args, `"command_id":"`) {
						t.Fatal(args)
					}
					f.turns--
				}
				return `{"ok":true}`, nil
			}
			r := Play(ctx, f, f.run, f.log, f.opts)
			switch scenario {
			case "missing close", "wrong ruler":
				if r.Reason != Unsupported || len(f.sent) != 0 {
					t.Fatal(r)
				}
			case "ambiguous owner":
				if !r.Pending || r.Closed || len(f.sent) != 1 {
					t.Fatal(r)
				}
			case "cancelled":
				if r.Reason != Cancelled || !r.Closed || len(f.sent) != 2 {
					t.Fatal(r)
				}
			case "complete":
				if r.Reason != Completed || !r.Closed || len(f.sent) != 3 || r.TurnsUsed != 1 {
					t.Fatal(r)
				}
			}
			if r.Closed && (f.sent[len(f.sent)-1].Tool != "end_session" || f.sent[len(f.sent)-1].Replay != journal.Never) {
				t.Fatal(f.sent)
			}
		})
	}
}

func TestFreeReadAndRequestID(t *testing.T) {
	f := setup(t, 1)
	f.schema["scan_sector"] = `{"type":"object"}`
	f.schema["order"] = strings.ReplaceAll(f.schema["scan"], "action_id", "request_id")
	f.opts.Tools["scan_sector"] = Tool{Kind: Free}
	f.opts.Tools["order"] = Tool{Kind: Write, ID: "request_id", Fields: map[string]string{"request_id": "string", "expected_revision": "string"}, Ack: ack}
	f.opts.Decide = func(_ context.Context, s State) Decision {
		switch s.LastTool {
		case "":
			return Decision{Tool: "scan_sector"}
		case "scan_sector":
			return Decision{Tool: "order", Op: price(1)}
		}
		return Decision{Stop: true}
	}
	f.respond = func(_ context.Context, tool, args string) (string, error) {
		if tool == "order" {
			if !strings.Contains(args, `"request_id":"`) {
				t.Fatal(args)
			}
			f.turns--
		}
		return `{"ok":true}`, nil
	}
	if r := f.play(); r.Reason != Completed || r.TurnsUsed != 1 || len(f.sent) != 1 || f.sent[0].Tool != "order" {
		t.Fatal(r)
	}
}
