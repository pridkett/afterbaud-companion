// Package policy gates delegated play. Only trusted adapters construct
// operations. Model output may select a candidate, never supply its effects,
// cost, authority or dispatch function.
package policy

import (
	"context"
	"errors"
	"maps"
	"strings"
	"sync"
	"time"
)

type Mode string

const (
	Shared     Mode = "shared"
	Autonomous Mode = "autonomous"
)

// Actions is a set. Include every effect of the proposed operation. There
// is deliberately no operation for reset, retirement or account deletion.
type Actions uint16

const (
	Observe Actions = 1 << iota
	Play
	Register
	PublicSpeech
	PvP
	Gift
	Purchase
	Image
	Infer

	sensitive = Register | PublicSpeech | PvP | Gift | Purchase
	all       = Observe | Play | sensitive | Image | Infer
)

type Target struct {
	Board, Account, Game, Character string
}

type Task struct {
	Target  Target
	Mode    Mode
	Allowed Actions
	Limits  Limits
}

// Zero allows no consumption of the corresponding budget. Duration must
// be positive unless the caller explicitly relies on context cancellation.
// SpendMicros uses millionths of one configured currency unit.
type Limits struct {
	Duration                time.Duration
	UntilCanceled           bool
	Turns, MinHealth, Calls int
	Reserves                map[string]int
	SpendMicros             int64
	// AllowUnpricedInference caps inference by Calls alone. An unknown
	// provider price is distinct from a known zero price.
	AllowUnpricedInference bool
}

// Authority is a fresh verified snapshot for the exact target and task.
// Allowed comes from the game mode or current invitation. Read and Write
// come from the board. A nil balance means unknown.
type Authority struct {
	Target        Target
	Mode          Mode
	Allowed       Actions
	Read, Write   bool
	Health, Turns *int
	Resources     map[string]int
}

type Refresh func(context.Context) (Authority, error)

type Operation struct {
	Action Actions
	Cost   Cost
}

// Cost is a conservative upper bound for one attempt. Mark Known only when
// every effect is bounded, including a zero price for free inference.
type Cost struct {
	Known         bool
	Turns, Health int
	Resources     map[string]int
	SpendMicros   int64
}

var (
	ErrDenied  = errors.New("task permission denied")
	ErrCost    = errors.New("operation cost unknown or invalid")
	ErrLimit   = errors.New("task budget exceeded")
	ErrReserve = errors.New("insufficient or unknown balance for reserve")
	ErrBusy    = errors.New("another operation is in progress")
)

// Run owns the remaining budgets and serializes checks through dispatch.
type Run struct {
	mu       sync.Mutex
	task     Task
	refresh  Refresh
	deadline time.Time
}

func New(task Task, local Actions, refresh Refresh) (*Run, error) {
	t := task.Target
	for _, id := range []string{t.Board, t.Account, t.Game, t.Character} {
		if id == "" || strings.TrimSpace(id) != id {
			return nil, errors.New("need a board, account, installation and character")
		}
	}
	if refresh == nil || (task.Mode != Shared && task.Mode != Autonomous) ||
		(task.Allowed|local)&^all != 0 || task.Allowed&local == 0 {
		return nil, ErrDenied
	}
	l := task.Limits
	if l.Duration < 0 || (l.Duration == 0) != l.UntilCanceled {
		return nil, errors.New("choose a positive duration or run until canceled")
	}
	if l.Turns < 0 || l.MinHealth < 0 || l.Calls < 0 || l.SpendMicros < 0 || !validResources(l.Reserves) {
		return nil, errors.New("need nonnegative task limits")
	}
	if l.AllowUnpricedInference && (l.SpendMicros != 0 || l.Calls == 0) {
		return nil, errors.New("unpriced inference requires a call limit without a currency budget")
	}
	task.Allowed &= local
	task.Limits.Reserves = maps.Clone(l.Reserves)
	r := &Run{task: task, refresh: refresh}
	if !l.UntilCanceled {
		r.deadline = time.Now().Add(l.Duration)
	}
	return r, nil
}

func validResources(m map[string]int) bool {
	for name, amount := range m {
		if name == "" || strings.TrimSpace(name) != name || amount < 0 {
			return false
		}
	}
	return true
}

func (r *Run) Target() Target { return r.task.Target }

// Dispatch checks and reserves for exactly one attempt, including failed
// requests. The caller must send only that operation and honor its context.
// A concurrent proposal must be reconsidered after the in-flight operation.
func (r *Run) Dispatch(ctx context.Context, op Operation, send func(context.Context) error) error {
	if !r.mu.TryLock() {
		return ErrBusy
	}
	defer r.mu.Unlock()
	if !r.deadline.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, r.deadline)
		defer cancel()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c := op.Cost
	// Only the price of a single model call may be unknown. Gameplay,
	// including purchases and paid scans, always requires a known cost.
	unpriced := r.task.Limits.AllowUnpricedInference && op.Action == Infer && c.SpendMicros == 0 && c.Turns == 0 && c.Health == 0 && len(c.Resources) == 0
	if (!c.Known && !unpriced) || c.Turns < 0 || c.Health < 0 || c.SpendMicros < 0 || !validResources(c.Resources) {
		return ErrCost
	}
	need := op.Action
	if send == nil || need == 0 || need&^all != 0 {
		return ErrDenied
	}
	// A paid scan changes game state even if the adapter labels it Observe.
	if need&sensitive != 0 || c.Turns > 0 || c.Health > 0 || len(c.Resources) != 0 {
		need |= Play
	}
	if (need&Infer != 0 && need != Infer) || need&^r.task.Allowed != 0 {
		return ErrDenied
	}
	l := &r.task.Limits
	if c.Turns > l.Turns || c.SpendMicros > l.SpendMicros || (need == Infer && l.Calls == 0) {
		return ErrLimit
	}

	a, err := r.refresh(ctx)
	if err != nil {
		return err
	}
	if a.Target != r.task.Target || a.Mode != r.task.Mode || a.Allowed&^all != 0 ||
		need&^a.Allowed != 0 || (!a.Read && !a.Write) ||
		(need&(Observe|Image) != 0 && !a.Read) || (need&Play != 0 && !a.Write) {
		return ErrDenied
	}
	if a.Turns != nil && c.Turns > *a.Turns {
		return ErrLimit
	}
	if !l.canAfford(c, a) {
		return ErrReserve
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	l.Turns -= c.Turns
	l.SpendMicros -= c.SpendMicros
	if need == Infer {
		l.Calls--
	}
	return send(ctx)
}

func (l Limits) canAfford(c Cost, a Authority) bool {
	if l.MinHealth > 0 || c.Health > 0 {
		if a.Health == nil || *a.Health < c.Health || *a.Health-c.Health < l.MinHealth {
			return false
		}
	}
	for name, reserve := range l.Reserves {
		if balance, ok := a.Resources[name]; !ok || balance < reserve || balance-reserve < c.Resources[name] {
			return false
		}
	}
	for name, amount := range c.Resources {
		if balance, ok := a.Resources[name]; !ok || balance < amount {
			return false
		}
	}
	return true
}

// TurnsLeft is the unreserved allowance for the remainder of this task.
func (r *Run) TurnsLeft() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.task.Limits.Turns
}
