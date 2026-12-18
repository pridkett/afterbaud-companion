package shift

import (
	"context"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/journal"
	"afterbaud-companion/internal/policy"
	"afterbaud-companion/internal/structured"
)

// Structured jobs share the console jobs' identity, journal, budget and
// checkout. A hybrid job may run a guarded console before making orders.
type structuredJob func(context.Context, *session, structured.Board, *journal.Journal) console.Result

var jobs = map[string]structuredJob{}

func registerJob(id string, job structuredJob) {
	if id == "" || job == nil || jobs[id] != nil || games[id] != nil {
		panic("invalid structured job")
	}
	jobs[id] = job
}

func (s *session) play(ctx context.Context, log *journal.Journal, family string) console.Result {
	if job := jobs[s.opts.Game]; job != nil {
		b, ok := s.board.(structured.Board)
		if !ok {
			return console.Result{Closed: true, Reason: structured.Unsupported, Problems: []string{structured.Unsupported}}
		}
		return job(ctx, s, b, log)
	}
	options := games[family](s)
	if s.opts.Create {
		options.Open.Action |= policy.Register
	}
	return console.Play(ctx, s.board, s.run, log, options)
}

func jobResult(r structured.Result) console.Result {
	return console.Result{
		StateRead: r.StateRead, ActionAck: r.ActionAck,
		Reason: r.Reason, Problems: r.Problems, Steps: r.Steps,
		Turns: r.Turns, Closed: r.Closed, Pending: r.Pending,
	}
}
