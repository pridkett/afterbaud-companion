// Package outbox delivers approved visits and reconciles uncertain writes
// against the authenticated player's append-only board activity.
package outbox

import (
	"context"
	"errors"
	"reflect"

	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/report"
)

type Board interface {
	Identity() (string, string)
	RefreshGrant(context.Context, string) (bool, bool, error)
	Presence(context.Context, string) (link.Seats, error)
	Activity(context.Context, string, string) (link.Activity, error)
	ReportGame(context.Context, report.Checkout) (bool, error)
}

type mode int

const (
	review mode = iota
	reconcile
	send
	retry
)

// Submit sends approved parts after the adapter releases its owned session.
// It can recover a lost success but never repeats an uncertain request.
func Submit(ctx context.Context, b Board, p profile.Profile, id string) (Status, error) {
	return run(ctx, b, p, id, send)
}

// Retry explicitly authorizes another attempt after checking for a receipt.
func Retry(ctx context.Context, b Board, p profile.Profile, id string) (Status, error) {
	return run(ctx, b, p, id, retry)
}

// Reconcile looks up an outstanding receipt without sending any reports.
func Reconcile(ctx context.Context, b Board, p profile.Profile, id string) (Status, error) {
	return run(ctx, b, p, id, reconcile)
}

// Review is offline. Inspect report.Load separately for the evidence.
func Review(p profile.Profile, id string) (Status, error) {
	return run(context.Background(), nil, p, id, review)
}

func run(ctx context.Context, b Board, p profile.Profile, id string, action mode) (Status, error) {
	v, policy, err := report.Load(p, id)
	if err != nil {
		return Status{}, err
	}
	plan, err := v.Build(report.DailyLimit)
	if err != nil {
		return Status{}, err
	}
	box, err := open(p, id, v, plan)
	if err != nil {
		return Status{}, err
	}
	defer box.dir.Close()
	e := box.current
	if policy != report.File {
		e.Reason = "approval required"
		if action != review {
			return e.Status, errors.New(e.Reason)
		}
	}
	if action == review || e.Filed == e.Total {
		return e.Status, nil
	}
	board, account := b.Identity()
	if p.BoardID != board || p.AccountID != account {
		return e.Status, link.ErrIdentity
	}
	if v.Day == "" {
		return box.stop("missing visit board day")
	}
	if action == reconcile && e.Pending == nil && e.Reason != "" {
		return e.Status, errors.New(e.Reason)
	}
	for _, other := range box.Entries {
		if other != e && other.Pending != nil {
			return box.stop("another visit has an unresolved receipt for this day")
		}
	}
	for e.Filed < e.Total {
		if e.Filed >= len(plan.Parts) {
			return box.stop(quota)
		}
		part := plan.Parts[e.Filed]
		if action == reconcile && e.Pending == nil {
			return box.stop("no outstanding receipt, parts remain unsent")
		}
		if err := box.deliver(ctx, b, part, action); err != nil {
			return e.Status, err
		}
	}
	return e.Status, nil
}

const (
	quota    = "daily limit of 32 reports reached"
	unknown  = "receipt missing, reconcile before retry"
	rollover = "board day changed, retained locally"
)

// Retained identifies a final local hold when the original day or its
// quota prevents further delivery. Never automatically retry this checkout.
func (s Status) Retained() bool { return s.Reason == rollover || s.Reason == quota }

func (m *mailbox) stop(reason string) (Status, error) {
	m.current.Reason = reason
	if err := m.save(); err != nil {
		return m.current.Status, err
	}
	return m.current.Status, errors.New(reason)
}

func (m *mailbox) confirm() error {
	e := m.current
	e.Filed++
	e.Pending = nil
	e.Reason = ""
	return m.save()
}

func (m *mailbox) deliver(ctx context.Context, b Board, c report.Checkout, action mode) error {
	stop := func(reason string) error { _, err := m.stop(reason); return err }
	e := m.current
	read, write, err := b.RefreshGrant(ctx, c.Game)
	if err != nil || (!read && !write) {
		return stop("cannot verify player grant")
	}
	// Use the same snapshot for reconciliation and the quota check. After
	// midnight the original day is still readable but can never be written.
	today, err := b.Activity(ctx, c.Game, "")
	if err != nil {
		return stop("cannot verify board activity")
	}
	if e.Pending != nil {
		a := today
		if today.Day != e.Day {
			a, err = b.Activity(ctx, c.Game, e.Day)
			if err != nil || a.Day != e.Day {
				return stop("cannot verify original board day, receipt pending")
			}
		}
		switch e.Pending.matches(a.Reports, c) {
		case 1:
			return m.confirm()
		case 0:
			if today.Day != e.Day {
				return stop(rollover)
			}
			if action != retry {
				return stop(unknown)
			}
		default:
			return stop("ambiguous board activity, receipt pending")
		}
	}
	if today.Day != e.Day {
		return stop(rollover)
	}
	if !write {
		return stop("missing Player write grant")
	}
	if len(today.Reports) >= report.DailyLimit {
		return stop(quota)
	}
	if !today.Played && c.Status != "blocked" {
		return stop("no gameplay recorded for this board day")
	}
	seats, err := b.Presence(ctx, c.Game)
	if err != nil || seats.Console || seats.Terminal {
		return stop("cannot confirm session closed")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Commit before the call. A crash here is indistinguishable from a
	// successful write followed by a missing reply.
	prior := e.Pending
	e.Pending = &attempt{Count: len(today.Reports), Prefix: digest(today.Reports)}
	e.Reason = unknown
	if err := m.save(); err != nil {
		return err
	}
	saved, err := b.ReportGame(ctx, c)
	switch {
	case errors.Is(err, link.ErrDeclined), err == nil && !saved:
		if prior != nil {
			e.Pending = prior
			return stop("retry rejected, original receipt pending")
		}
		e.Pending = nil
		return stop("board rejected checkout")
	case err != nil:
		return errors.New(unknown)
	default:
		return m.confirm()
	}
}

// Compare the complete original prefix (including timestamps) and every
// field of each new checkout. Summary text alone does not identify a visit.
func (p attempt) matches(reports []link.Report, c report.Checkout) int {
	if len(reports) < p.Count || (p.Count > 0 && digest(reports[:p.Count]) != p.Prefix) {
		return -1
	}
	n := 0
	for _, r := range reports[p.Count:] {
		if reflect.DeepEqual(r.Checkout, c) {
			n++
		}
	}
	return n
}
