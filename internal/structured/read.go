package structured

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"afterbaud-companion/internal/policy"
)

func (p *player) allowed(ctx context.Context, name string, write bool) bool {
	r, w, err := p.board.RefreshGrant(ctx, p.target.Game)
	return err == nil && r && (!write || w) && ctx.Err() == nil &&
		string(p.board.GameSchema(p.target.Game, name)) == p.tools[name].raw
}

var observeOp = policy.Operation{Action: policy.Observe, Cost: policy.Cost{Known: true}}

func (p *player) observe(ctx context.Context, name string, args map[string]any, revision any) (json.RawMessage, string) {
	t := p.tools[name]
	data := p.encode(t, args, revision)
	if data == nil {
		return nil, Unsupported
	}
	var raw json.RawMessage
	err := p.run.Dispatch(ctx, observeOp, func(ctx context.Context) error {
		if !p.allowed(ctx, name, false) {
			return policy.ErrDenied
		}
		return p.board.StructuredCall(ctx, p.target.Game, name, data, &raw)
	})
	if ctx.Err() != nil {
		return nil, Cancelled
	}
	if err != nil {
		return nil, Denied
	}
	return raw, ""
}

func (p *player) read(ctx context.Context) (State, string) {
	raw, problem := p.observe(ctx, p.opts.Read, p.opts.ReadArgs, nil)
	if problem != "" {
		return State{}, problem
	}
	view, problem := p.decode(raw)
	if problem == "" {
		p.result.StateRead = true
	}
	return view, problem
}

func (p *player) decode(raw json.RawMessage) (State, string) {
	state, err := p.opts.Decode(raw)
	if err != nil || state.Character != p.target.Character || (state.Turns != nil && (*state.Turns < 0 || *state.Turns > 999999999)) {
		return State{}, Invalid
	}
	switch r := state.Revision.(type) {
	case string:
		if strings.TrimSpace(r) == "" {
			return State{}, Invalid
		}
	case int64:
		if r < 0 {
			return State{}, Invalid
		}
	default:
		return State{}, Invalid
	}
	state.Data = raw
	p.result.Turns = nil
	if state.Turns != nil {
		p.result.Turns = new(*state.Turns)
		state.Turns = new(*state.Turns)
	}
	return state, ""
}

// Each wait consumes one step and one short bounded request. Never apply
// a delta to a different base, including after an out-of-order delivery.
func (p *player) wait(ctx context.Context, d Decision, view State) (State, string) {
	bounded, cancel := context.WithTimeout(ctx, waitLimit+time.Second)
	defer cancel()
	raw, problem := p.observe(bounded, d.Tool, d.Args, view.Revision)
	if problem != "" {
		return State{}, problem
	}
	var event struct {
		Base, Revision string
		Unchanged      bool
	}
	if json.Unmarshal(raw, &event) == nil && event.Revision != "" {
		if event.Unchanged && event.Revision == view.Revision {
			view.Last, view.LastTool, view.Stale = nil, "", false
			return view, ""
		}
		if !event.Unchanged && event.Base == "" {
			return p.decode(raw)
		}
		if !event.Unchanged && event.Base == view.Revision && p.opts.Merge != nil {
			if next, ok := p.opts.Merge(view.Data, raw); ok {
				if v, reason := p.decode(next); reason == "" && v.Revision == event.Revision {
					return v, ""
				}
			}
		}
	}
	return p.read(ctx)
}
