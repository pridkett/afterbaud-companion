// Package structured runs bounded jobs on revision-checked player tools.
// A trusted adapter supplies the wire contract and interprets private views.
package structured

import (
	"context"
	"encoding/json"
	"time"

	"afterbaud-companion/internal/journal"
	"afterbaud-companion/internal/policy"
)

type Board interface {
	Identity() (string, string)
	RefreshGrant(context.Context, string) (bool, bool, error)
	GameSchema(string, string) json.RawMessage
	StructuredCall(context.Context, string, string, json.RawMessage, any) error
}

type Kind uint8

const (
	Free Kind = iota + 1
	Paid
	Write
	Wait
	Open
	Close
)

// Tool declares known input fields (including driver controls). A positive
// ReplayFor allows one immediate exact retry after a lost reply. Ack must
// establish the outcome of the original request, even for a replay.
type Tool struct {
	Kind      Kind
	Fields    map[string]string
	ID        string
	ReplayFor time.Duration
	Ack       func(journal.Intent, json.RawMessage) journal.Outcome
}

// Acquire verifies the returned character and exclusive ownership before
// yielding a handle. An empty handle leaves the open unresolved.
type Session struct {
	Open, Close, Field string
	Args               map[string]any
	Op                 policy.Operation
	Acquire            func(json.RawMessage) (character, handle string)
}

type Options struct {
	Tools    map[string]Tool
	Read     string
	ReadArgs map[string]any
	Decode   func(json.RawMessage) (State, error)
	Decide   func(context.Context, State) Decision
	MaxSteps int
	Session  *Session
	// Merge applies one contiguous wait delta to a full cached view.
	// Return false for incomplete history or unrecognized changes.
	Merge func(view, delta json.RawMessage) (json.RawMessage, bool)
	// Reconcile is an optional authoritative read, never a send. It can
	// settle even an earlier job's pending intent, but cannot replay it.
	Reconcile journal.Check
}

// State is private and read-only. Decode supplies Character, Revision
// (string or int64) and optional remaining Turns. Last is the most recent
// auxiliary read or action receipt. Stale asks for an entirely new plan.
type State struct {
	Character string
	Revision  any
	Turns     *int
	Data      json.RawMessage
	LastTool  string
	Last      json.RawMessage
	Stale     bool
}

type Decision struct {
	Tool string
	Args map[string]any
	Op   policy.Operation
	Stop bool
}

// TurnsUsed sums observed balance decreases after acknowledged orders,
// independently of the conservative policy reservations on every attempt.
type Result struct {
	Reason               string
	Problems             []string
	Steps, TurnsUsed     int
	Turns                *int
	Closed, Pending      bool
	StateRead, ActionAck bool
}

const (
	Completed   = "completed"
	Denied      = "denied"
	Unsupported = "unsupported structured tool or schema"
	Cancelled   = "cancelled"
	Pending     = "unresolved action"
	Refused     = "refused"
	Invalid     = "invalid visible state"
)

type player struct {
	board   Board
	run     *policy.Run
	log     *journal.Journal
	opts    Options
	target  policy.Target
	tools   map[string]contract
	session string
	result  Result
}

// Play requires the character journal lock for the entire job. Cleanup
// may outlive cancellation only to release this job's verified handle.
func Play(ctx context.Context, board Board, run *policy.Run, log *journal.Journal, opts Options) Result {
	p := player{board: board, run: run, log: log, opts: opts}
	p.result.Reason = p.play(ctx)
	if p.session != "" && !p.result.Pending {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, problem := p.write(cleanup, Decision{Tool: opts.Session.Close}, nil)
		p.result.Closed = problem == ""
		if problem != "" {
			p.result.Problems = append(p.result.Problems, "close: "+problem)
			if p.result.Reason == Completed {
				p.result.Reason = "close failed"
			}
		}
	}
	if p.result.Reason != Completed {
		p.result.Problems = append(p.result.Problems, p.result.Reason)
	}
	return p.result
}

func (p *player) play(ctx context.Context) string {
	o := p.opts
	if p.board == nil || p.run == nil || p.log == nil || o.Decode == nil || o.Decide == nil || o.MaxSteps < 1 || o.MaxSteps > 512 {
		return Denied
	}
	p.target = p.run.Target()
	p.result.Closed = o.Session == nil
	b, a := p.board.Identity()
	if p.target != p.log.Target() || b != p.target.Board || a != p.target.Account {
		return Denied
	}
	if _, p.result.Pending = p.log.Pending(); p.result.Pending {
		// A previous job may have spent its entire approved budget.
		p.recover(ctx, nil, nil)
		if p.result.Pending {
			return Pending
		}
		return "previous action reconciled"
	}
	if !p.discover() {
		return Unsupported
	}
	if s := o.Session; s != nil {
		if _, problem := p.write(ctx, Decision{Tool: s.Open, Args: s.Args, Op: s.Op}, nil); problem != "" {
			return problem
		}
		if p.session == "" {
			return "session ownership unconfirmed"
		}
	}
	view, problem := p.read(ctx)
	for problem == "" {
		if ctx.Err() != nil {
			return Cancelled
		}
		d := o.Decide(ctx, view)
		if ctx.Err() != nil {
			return Cancelled
		}
		if d.Stop && d.Tool == "" {
			return Completed
		}
		if p.result.Steps >= o.MaxSteps {
			return "step limit"
		}
		t, ok := p.tools[d.Tool]
		if d.Stop || !ok || t.Kind == Open || t.Kind == Close {
			return Unsupported
		}
		if t.Kind == Free || t.Kind == Wait {
			// Free reads have a fixed zero-cost contract. A decision
			// claiming any additional effects contradicts that contract.
			c := d.Op.Cost
			if d.Op.Action&^policy.Observe != 0 || c.Turns != 0 || c.Health != 0 || c.SpendMicros != 0 || len(c.Resources) != 0 {
				return Denied
			}
		}
		p.result.Steps++
		switch t.Kind {
		case Wait:
			view, problem = p.wait(ctx, d, view)
		case Free:
			var raw json.RawMessage
			raw, problem = p.observe(ctx, d.Tool, d.Args, view.Revision)
			if problem == "" {
				old := view.Revision
				view, problem = p.read(ctx)
				if view.Revision == old {
					view.LastTool, view.Last = d.Tool, raw
				} else {
					view.Stale = true
				}
			}
		case Paid, Write:
			// Inference and user interaction may have taken arbitrarily
			// long. Discard stale proposals before reserving their cost.
			planned := view.Revision
			view, problem = p.read(ctx)
			if problem != "" {
				return problem
			}
			if view.Revision != planned {
				view.Stale = true
				continue
			}
			if view.Turns != nil && d.Op.Cost.Turns > *view.Turns {
				return Denied
			}
			before := view
			raw, status := p.write(ctx, d, view.Revision)
			if status != "" && status != stale && status != Refused {
				return status
			}
			view, problem = p.read(ctx)
			if problem != "" {
				return problem
			}
			if status != "" {
				if status == Refused && view.Revision == before.Revision {
					return Refused
				}
				view.Stale = true
				continue
			}
			p.result.ActionAck = len(raw) != 0
			view.LastTool, view.Last = d.Tool, raw
			if before.Turns != nil && view.Turns != nil {
				used := *before.Turns - *view.Turns
				p.result.TurnsUsed += max(0, used)
				if used > d.Op.Cost.Turns {
					return "unexpected turn cost"
				}
			}
		}
	}
	return problem
}
