package structured

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"afterbaud-companion/internal/journal"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/policy"
)

const stale = "stale revision"

func (p *player) write(ctx context.Context, d Decision, revision any) (json.RawMessage, string) {
	t := p.tools[d.Tool]
	op := d.Op
	op.Action |= policy.Play
	if t.Kind == Paid {
		op.Action |= policy.Observe
		c := op.Cost
		if c.Turns <= 0 && c.Health <= 0 && len(c.Resources) == 0 && c.SpendMicros <= 0 {
			return nil, Denied
		}
	}
	raw := p.encode(t, d.Args, revision)
	if raw == nil {
		return nil, Unsupported
	}
	intent := journal.Intent{Tool: d.Tool, Args: string(raw)}
	if t.ReplayFor > 0 {
		intent.Replay = journal.Structured
	}
	var reply json.RawMessage
	var lost, replaying, denied bool
	send := func(ctx context.Context, in journal.Intent) (journal.Outcome, error) {
		outcome := journal.Unknown
		attempt := func(ctx context.Context) error {
			if !p.allowed(ctx, in.Tool, true) {
				return policy.ErrDenied
			}
			reply = nil
			err := p.board.StructuredCall(ctx, p.target.Game, in.Tool, json.RawMessage(in.Args), &reply)
			switch {
			case errors.Is(err, link.ErrDeclined):
				if !replaying {
					outcome = journal.Rejected
				}
			case err != nil:
				lost = true
			case t.Kind == Open:
				character, handle := p.opts.Session.Acquire(reply)
				if character == p.target.Character && strings.TrimSpace(handle) != "" {
					p.session = handle
					outcome = journal.Applied
				}
			default:
				outcome = t.Ack(in, reply)
			}
			return nil
		}
		// Only returning our verified handle can outlive the policy
		// deadline. The journal and current grant still guard that call.
		var err error
		if t.Kind == Close {
			err = attempt(ctx)
		} else {
			err = p.run.Dispatch(ctx, op, attempt)
		}
		if err != nil && !replaying {
			denied = true
			outcome = journal.Rejected
		}
		return outcome, nil
	}
	err := p.log.Dispatch(ctx, intent, send)
	if err == journal.ErrPending {
		replaying = true
		var retry journal.Send
		if lost && intent.Replay == journal.Structured {
			started, _ := p.log.Status()
			// Bound the entire retry, including grant and policy refresh,
			// by the original deduplication window.
			bounded, cancel := context.WithDeadline(ctx, started.Add(min(time.Minute, t.ReplayFor)))
			defer cancel()
			ctx = bounded
			retry = send
		}
		err = p.recover(ctx, &intent, retry)
	}
	_, p.result.Pending = p.log.Pending()
	switch {
	case p.result.Pending:
		p.result.Turns = nil
		return nil, Pending
	case err == journal.ErrStale:
		return nil, stale
	case denied || (ctx.Err() != nil && err != nil):
		if ctx.Err() != nil {
			return nil, Cancelled
		}
		return nil, Denied
	case err == journal.ErrRejected:
		return nil, Refused
	case err != nil:
		return nil, "journal unavailable"
	}
	if t.Kind == Paid || t.Kind == Write {
		p.result.Turns = nil
	}
	return reply, ""
}

// Only a transport loss in this very job can trigger a replay. A stale
// revision on its own proves neither success nor non-execution.
func (p *player) recover(ctx context.Context, current *journal.Intent, retry journal.Send) error {
	err := p.log.Recover(ctx, func(ctx context.Context, in journal.Intent) (journal.Outcome, error) {
		if current != nil && *current != in {
			return journal.Unknown, nil
		}
		if p.opts.Reconcile != nil {
			out := journal.Unknown
			err := p.run.Dispatch(ctx, observeOp, func(ctx context.Context) error {
				r, _, err := p.board.RefreshGrant(ctx, p.target.Game)
				if err != nil || !r {
					return policy.ErrDenied
				}
				out, err = p.opts.Reconcile(ctx, in)
				return err
			})
			if err != nil || out != journal.Retry {
				return out, err
			}
		}
		if current == nil || retry == nil || ctx.Err() != nil {
			return journal.Unknown, nil
		}
		if _, problem := p.read(ctx); problem != "" {
			return journal.Unknown, nil
		}
		return journal.Retry, nil
	}, retry)
	_, p.result.Pending = p.log.Pending()
	return err
}
