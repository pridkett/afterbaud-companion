package shift

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/journal"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/policy"
	"afterbaud-companion/internal/structured"
)

func init() {
	registerJob("exultimate", exultimate)
	RegisterSolo("exultimate", ExultimateSupported)
}

func exultimateTools() map[string]structured.Tool {
	action := func(arg string) structured.Tool {
		return structured.Tool{Kind: structured.Write, ID: "action_id", Fields: map[string]string{
			"action_id": "string", "expected_revision": "string", arg: "string",
		}, Ack: exultimateAck, ReplayFor: 10 * time.Second}
	}
	return map[string]structured.Tool{
		"join_fresh": {Kind: structured.Open, Fields: map[string]string{"alias": "string"}},
		"leave":      {Kind: structured.Close, Fields: map[string]string{"session": "string"}, Ack: exultimateAck},
		"look":       {Kind: structured.Free, Fields: map[string]string{"page": "integer", "since": "string", "grid": "boolean"}},
		"who":        {Kind: structured.Free, Fields: map[string]string{"page": "integer", "since": "string"}},
		"wait":       {Kind: structured.Wait, Fields: map[string]string{"since": "string", "timeout_ms": "integer", "events": "array", "grid": "boolean"}},
		"choose":     action("choice"),
		"walk_to":    action("target"),
	}
}

// ExultimateSupported checks the dedicated capability without logging in.
func ExultimateSupported(b interface {
	GameSchema(string, string) json.RawMessage
}, game string) bool {
	for name, tool := range exultimateTools() {
		if !structured.Supported(b.GameSchema(game, name), tool) {
			return false
		}
	}
	return true
}

type exReceipt struct {
	ID                        string `json:"action_id"`
	Session, Revision, Result string
	Deadline                  int64 `json:"deadline_ms"`
}

func exultimateAck(in journal.Intent, raw json.RawMessage) journal.Outcome {
	var req, reply exReceipt
	if json.Unmarshal([]byte(in.Args), &req) != nil || json.Unmarshal(raw, &reply) != nil {
		return journal.Unknown
	}
	if in.Tool == "leave" {
		if req.Session != "" && reply.Session == req.Session {
			return journal.Applied
		}
		return journal.Unknown
	}
	if req.ID == "" || req.ID != reply.ID || reply.Revision == "" || reply.Deadline <= 0 {
		return journal.Unknown
	}
	if in.Tool == "choose" && reply.Result == "chosen" {
		return journal.Applied
	}
	if in.Tool == "walk_to" {
		switch reply.Result {
		case "arrived", "blocked", "interrupted", "injured", "dialogue", "stopped", "cancelled", "timeout", "unavailable":
			return journal.Applied
		}
	}
	return journal.Unknown
}

// The world binds reads and actions to the play grant. Only leave takes
// the session token. Never let a delayed call outlive the idle lease and
// reach a replacement seat. A stale leave is safe even after takeover.
type headlessSeat struct {
	structured.Board
	*session
	until  time.Time
	busy   bool
	marked bool
	waited bool
}

func (h *headlessSeat) StructuredCall(ctx context.Context, game, tool string, args json.RawMessage, out any) error {
	if tool == "leave" {
		return h.Board.StructuredCall(ctx, game, tool, args, out)
	}
	seats, err := h.board.Presence(ctx, game)
	if err != nil || seats.Terminal {
		h.busy = seats.Terminal
		return link.ErrDeclined
	}
	start := time.Now()
	if tool != "join_fresh" {
		if !start.Before(h.until) {
			return link.ErrDeclined
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, h.until)
		defer cancel()
	}
	err = h.Board.StructuredCall(ctx, game, tool, args, out)
	if err == nil {
		// Start at dispatch, reserving ten seconds of the worker's minute.
		h.until = start.Add(50 * time.Second)
	}
	return err
}

func exultimate(ctx context.Context, s *session, b structured.Board, log *journal.Journal) console.Result {
	// Admission can register the first player even before the title menu.
	if !s.opts.Create {
		s.result.Recap = "Headless admission requires -create."
		return console.Result{Reason: console.Denied}
	}
	h := &headlessSeat{Board: b, session: s}
	r := structured.Play(ctx, h, s.run, log, structured.Options{
		Tools: exultimateTools(), Read: "look", Decode: h.decode, Decide: h.decide,
		MaxSteps: s.opts.Turns + 32,
		Session: &structured.Session{
			Open: "join_fresh", Close: "leave", Field: "session",
			Args: map[string]any{"alias": s.opts.Character},
			Op:   policy.Operation{Action: policy.Register, Cost: policy.Cost{Known: true}},
			Acquire: func(raw json.RawMessage) (string, string) {
				var token struct{ Alias, Session string }
				if json.Unmarshal(raw, &token) != nil {
					return "", ""
				}
				return token.Alias, token.Session
			},
		},
	})
	if h.busy && !r.Pending && len(r.Problems) > 0 {
		r.Reason = console.Busy
		// Keep a separate cleanup failure visible.
		r.Problems[len(r.Problems)-1] = console.Busy
	}
	return jobResult(r)
}

type exPage struct {
	Panel, Revision, Base, Control, Question string
	Unchanged                                bool
	Choices, Lines                           []string
	Objects                                  []struct{ ID, Action string }
}

func (h *headlessSeat) decode(raw json.RawMessage) (structured.State, error) {
	var page exPage
	if json.Unmarshal(raw, &page) != nil || page.Unchanged || page.Base != "" || page.Control != "" || page.Question != "" || page.Panel == "" {
		return structured.State{}, policy.ErrDenied
	}
	// The exact alias was verified by join_fresh on the reserved account.
	return structured.State{Character: h.opts.Character, Revision: page.Revision}, nil
}

func (h *headlessSeat) decide(ctx context.Context, v structured.State) structured.Decision {
	stop := structured.Decision{Stop: true}
	if !h.marked {
		if v.LastTool != "who" {
			return structured.Decision{Tool: "who"}
		}
		var roster exPage
		if json.Unmarshal(v.Last, &roster) != nil || roster.Panel != "who" || roster.Revision == "" || !slices.Contains(roster.Lines, "[agent] "+h.opts.Character) {
			h.result.Recap = "Agent badge unconfirmed."
			return stop
		}
		h.marked = true
		h.result.Status = "paused"
	}
	var page exPage
	if json.Unmarshal(v.Data, &page) != nil {
		return stop
	}
	finish := func(summary, next string) structured.Decision {
		h.result.Status = "finished"
		h.result.Recap = summary
		h.next = next
		return stop
	}
	// A walk is a single attempt, even if the target disappears or a
	// conversation starts. Never cache handles or cross an arch.
	if v.LastTool == "walk_to" {
		var receipt exReceipt
		if json.Unmarshal(v.Last, &receipt) == nil && receipt.Result == "arrived" && page.Panel == "world" {
			return finish("Reached a visible speaker.", "Review the speaker before starting a conversation.")
		}
		h.result.Recap = "Route interrupted. Check the current view before moving."
		return stop
	}
	if v.Stale {
		h.result.Recap = "View changed. Review the current realm before continuing."
		return stop
	}
	// The worker admits one action per tick, including during dialogue.
	// Pace before the driver's second revision check.
	act := func(tool, field, value string) structured.Decision {
		select {
		case <-ctx.Done():
			return stop
		case <-time.After(210 * time.Millisecond):
		}
		return structured.Decision{Tool: tool, Args: map[string]any{field: value}, Op: policy.Operation{Cost: policy.Cost{Known: true, Turns: 1}}}
	}
	// Brief world frames can separate a scripted scene and dialogue.
	// Give the latter one bounded wait before selecting a target.
	if page.Panel == "busy" || page.Panel == "world" && !h.waited {
		h.waited = page.Panel == "world"
		return structured.Decision{Tool: "wait", Args: map[string]any{"events": []string{"panel"}}}
	}
	h.waited = false
	switch page.Panel {
	case "dialogue":
		if slices.Equal(page.Choices, []string{"continue"}) {
			return act("choose", "choice", "continue")
		}
		if len(page.Choices) > 0 && !slices.Contains(page.Choices, "continue") {
			return finish("Reached a dialogue choice.", "Read the dialogue and choose a reply.")
		}
	case "menu":
		if len(page.Choices) == 1 {
			switch choice := page.Choices[0]; choice {
			case "enter", "accept_look", "skip_lessons":
				return act("choose", "choice", choice)
			}
		}
	case "world":
		for _, obj := range page.Objects {
			if obj.Action == "Talk" && strings.TrimSpace(obj.ID) != "" {
				return act("walk_to", "target", obj.ID)
			}
		}
		return finish("Surveyed the first visible page. No speaker in sight.", "Look for a speaker on the next visible page.")
	}
	h.result.Recap = "Unrecognized panel. Review the current view."
	return stop
}
