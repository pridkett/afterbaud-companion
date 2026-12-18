// Package journal serializes game writes for one verified character.
// Trusted adapters supply the wire arguments, authority checks and acks.
package journal

import (
	"context"
	"errors"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"afterbaud-companion/internal/ledger"
	"afterbaud-companion/internal/policy"
)

var (
	ErrBusy        = ledger.ErrBusy
	ErrPending     = errors.New("action outcome uncertain, reconcile before further writes")
	ErrStale       = errors.New("stale revision, refresh state and replan")
	ErrRejected    = errors.New("action rejected")
	errInvalid     = errors.New("invalid or sensitive journal intent")
	errUnavailable = errors.New("journal unavailable, reopen and reconcile")
)

type Replay uint8

const (
	Never Replay = iota
	Console
	Structured
)

// Intent contains only the tool and its exact JSON argument object, never
// transport metadata. Set Replay only for a documented replay contract.
type Intent struct {
	Tool   string
	Args   string
	Replay Replay
}

type Outcome string

const (
	Unknown  Outcome = ""
	Applied  Outcome = "applied"
	Rejected Outcome = "rejected"
	Stale    Outcome = "stale"
	Retry    Outcome = "retry"
)

func (o Outcome) final() bool {
	return o == Applied || o == Rejected || o == Stale
}

// Send performs one policy-gated attempt. A transport error is Unknown.
// Return Rejected or Stale only for definitive non-execution.
type Send func(context.Context, Intent) (Outcome, error)

// Check reads authoritative state. Retry requires a current replay guarantee
// for this exact request, including any session ownership and time limits.
// A changed revision by itself cannot establish what happened.
type Check func(context.Context, Intent) (Outcome, error)

type Receipt struct {
	At      time.Time
	Digest  string
	Outcome Outcome
}

const history = 32

type state struct {
	Binding  string
	Started  time.Time
	Pending  *Intent
	Receipts []Receipt
}

// Journal holds the exclusive directory lock until Close. Keep it for a
// whole session. Readers may inspect the last published state during send.
type Journal struct {
	target  policy.Target
	mu      sync.Mutex
	dir     *os.File
	current atomic.Pointer[state]
}

func (j *Journal) Target() policy.Target { return j.target }

func (j *Journal) Close() error {
	if !j.mu.TryLock() {
		return ErrBusy
	}
	defer j.mu.Unlock()
	return j.close()
}

func (j *Journal) close() error {
	if j.dir == nil {
		return nil
	}
	err := j.dir.Close()
	j.dir = nil
	return err
}

// Pending returns private replay material. Do not print it.
func (j *Journal) Pending() (Intent, bool) {
	in := j.current.Load().Pending
	if in == nil {
		return Intent{}, false
	}
	return *in, true
}

// Status exposes the pending start time (zero if clear) and recent receipts.
func (j *Journal) Status() (time.Time, []Receipt) {
	s := j.current.Load()
	return s.Started, slices.Clone(s.Receipts)
}

// Dispatch persists a proposal before calling send exactly once. The caller
// must recheck policy and ownership inside send, including on a close.
func (j *Journal) Dispatch(ctx context.Context, in Intent, send Send) error {
	if !j.mu.TryLock() {
		return ErrBusy
	}
	defer j.mu.Unlock()
	if j.dir == nil {
		return errUnavailable
	}
	next := *j.current.Load()
	if next.Pending != nil {
		return ErrPending
	}
	if send == nil || !in.valid() {
		return errInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	next.Pending = &in
	next.Started = time.Now().UTC()
	if err := j.publish(next); err != nil {
		return err
	}
	return j.finish(send(ctx, in))
}

// Recover never repeats a request on its own. An authoritative observation
// can settle any intent without sending, even a non-replayable one.
func (j *Journal) Recover(ctx context.Context, check Check, send Send) error {
	if !j.mu.TryLock() {
		return ErrBusy
	}
	defer j.mu.Unlock()
	if j.dir == nil {
		return errUnavailable
	}
	in, ok := j.Pending()
	if !ok {
		return nil
	}
	if check == nil || ctx.Err() != nil {
		return ErrPending
	}
	out, err := check(ctx, in)
	if err != nil || out != Retry {
		return j.finish(out, err)
	}
	if in.Replay == Never || send == nil || ctx.Err() != nil {
		return ErrPending
	}
	return j.finish(send(ctx, in))
}

func (j *Journal) finish(out Outcome, err error) error {
	// Neither persist nor echo arbitrary board/transport errors.
	if err != nil || !out.final() {
		return ErrPending
	}
	next := *j.current.Load()
	in := next.Pending
	next.Pending = nil
	next.Started = time.Time{}
	receipts := append(slices.Clone(next.Receipts), Receipt{
		At: time.Now().UTC(), Digest: ledger.Digest([]byte(in.Tool + "\x00" + in.Args)), Outcome: out,
	})
	next.Receipts = receipts[max(0, len(receipts)-history):]
	if err := j.publish(next); err != nil {
		return err
	}
	switch out {
	case Rejected:
		return ErrRejected
	case Stale:
		return ErrStale
	default:
		return nil
	}
}
