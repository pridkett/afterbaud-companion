package console

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"afterbaud-companion/internal/journal"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/policy"
)

const (
	openTool  = "open_console"
	inputTool = "console_input"
	closeTool = "close_console"
)

type schemas interface {
	GameSchema(string, string) json.RawMessage
}

// StepSchema identifies a named ConsoleStep. No named steps are ever
// invoked during discovery or by the generic console driver.
func StepSchema(raw json.RawMessage) bool {
	var s struct {
		Type       string
		Properties map[string]struct{ Type string }
		Required   []string
	}
	return json.Unmarshal(raw, &s) == nil && s.Type == "object" &&
		len(s.Properties) == 3 && s.Properties["session"].Type == "string" &&
		s.Properties["step"].Type == "integer" && s.Properties["compact"].Type == "boolean" &&
		len(s.Required) == 2 && slices.Contains(s.Required, "session") && slices.Contains(s.Required, "step")
}

// Supported requires safe entry for an existing player even when a
// particular invocation will separately authorize registration.
func Supported(b schemas, game string) bool {
	return supported(b, game, true, false, map[string]bool{})
}

// Require each safety control explicitly, even when a worker accepts
// arbitrary extra fields. Check the exit tool before acquiring a seat.
func supported(board schemas, game string, existing, registerOnly bool, compact map[string]bool) bool {
	fields := map[string]map[string]string{
		openTool:  {"new_only": "boolean"},
		inputTool: {"session": "string", "keys": "string", "step": "integer", "expect_prompt": "string"},
		closeTool: {"session": "string"},
	}
	if registerOnly {
		fields[openTool]["register_only"] = "boolean"
	}
	if existing {
		fields[openTool]["existing_only"] = "boolean"
	}

	for tool, need := range fields {
		var schema struct {
			Type       string
			Properties map[string]struct{ Type string }
			Required   []string
		}
		if json.Unmarshal(board.GameSchema(game, tool), &schema) != nil || schema.Type != "object" {
			return false
		}
		if schema.Properties["compact"].Type == "boolean" {
			compact[tool] = true
			need["compact"] = "boolean"
		}
		for name, kind := range need {
			if schema.Properties[name].Type != kind {
				return false
			}
		}
		for _, name := range schema.Required {
			if need[name] == "" {
				return false
			}
		}
	}
	return true
}

func (p *player) check(ctx context.Context, tool string) string {
	r, w, err := p.board.RefreshGrant(ctx, p.game)
	if err != nil || !r || !w {
		return Denied
	}
	seats, err := p.board.Presence(ctx, p.game)
	if err != nil {
		return "unknown seat"
	}
	if tool == openTool {
		if seats.Terminal || seats.Console {
			return Busy
		}
	} else {
		if !seats.Console || p.session == "" {
			return "lost seat"
		}
		if tool == inputTool && seats.Terminal {
			return Busy
		}
	}
	return ""
}

// call records exact wire arguments. A single immediate replay is allowed
// for a lost or pending input reply only. Never retry a refusal, an open
// or a close. Failure to deliver a retry cannot settle the first attempt.
func (p *player) call(ctx context.Context, tool string, op policy.Operation, args map[string]any) (Frame, string) {
	if p.compact[tool] {
		args["compact"] = true
	}
	data, err := json.Marshal(args)
	if err != nil {
		return Frame{}, Denied
	}
	intent := journal.Intent{Tool: tool, Args: string(data)}
	if tool == inputTool {
		intent.Replay = journal.Console
	}
	op.Action |= policy.Play
	var f Frame
	var problem string
	var replay, retryable bool
	send := func(ctx context.Context, in journal.Intent) (journal.Outcome, error) {
		outcome := journal.Unknown
		sent := false
		f = Frame{}
		problem = ""
		attempt := func(ctx context.Context) error {
			if problem = p.check(ctx, tool); problem != "" || ctx.Err() != nil {
				return nil
			}
			sent = true
			err := p.board.ConsoleCall(ctx, p.game, in.Tool, json.RawMessage(in.Args), &f)
			switch {
			case errors.Is(err, link.ErrDeclined):
				problem = Refused
				if !replay {
					outcome = journal.Rejected
				}
			case err != nil:
				retryable = true
			default:
				step, _ := args["step"].(int)
				outcome, retryable = p.ack(tool, step, f)
			}
			return nil
		}
		var err error
		if tool == closeTool {
			// Relinquishing only our own handle must remain possible after
			// gameplay expires or a reserve is spent. The same fresh grant,
			// ownership and journal checks apply under the cleanup deadline.
			err = attempt(ctx)
		} else {
			err = p.run.Dispatch(ctx, op, attempt)
		}
		if !sent {
			if problem == "" {
				problem = Denied
			}
			if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
				problem = Cancelled
			}
			if !replay {
				outcome = journal.Rejected
			}
		}
		return outcome, nil
	}
	err = p.log.Dispatch(ctx, intent, send)
	if err == journal.ErrPending && retryable && intent.Replay == journal.Console && ctx.Err() == nil {
		replay = true
		err = p.log.Recover(ctx, func(ctx context.Context, in journal.Intent) (journal.Outcome, error) {
			started, _ := p.log.Status()
			if in != intent || time.Since(started) >= time.Minute || p.check(ctx, inputTool) != "" {
				return journal.Unknown, nil
			}
			return journal.Retry, nil
		}, send)
	}
	_, p.result.Pending = p.log.Pending()
	switch {
	case p.result.Pending:
		return Frame{}, Pending
	case err == journal.ErrStale:
		return Frame{}, Unexpected
	case err == journal.ErrRejected && problem != "":
		return Frame{}, problem
	case err != nil:
		if ctx.Err() != nil {
			return Frame{}, Cancelled
		}
		return Frame{}, "journal unavailable"
	}
	if replay {
		p.result.RecoveredInput = true
	}
	return f, ""
}

func (p *player) ack(tool string, step int, f Frame) (journal.Outcome, bool) {
	if strings.TrimSpace(f.Session) == "" || f.Ready && f.Done {
		return journal.Unknown, false
	}
	if tool == openTool {
		if f.Step != 0 {
			return journal.Unknown, false
		}
		p.session = f.Session
	} else if f.Session != p.session {
		return journal.Unknown, false
	}
	switch tool {
	case inputTool:
		// expect_prompt mismatch returns the previous ready step unchanged.
		if f.Ready && f.Step == step-1 {
			return journal.Stale, false
		}
		if f.Step != step {
			return journal.Unknown, false
		}
		if !f.Ready && !f.Done {
			return journal.Unknown, true
		}
	case closeTool:
		if !f.Done {
			return journal.Unknown, false
		}
	}
	p.result.Closed = f.Done
	return journal.Applied, false
}
