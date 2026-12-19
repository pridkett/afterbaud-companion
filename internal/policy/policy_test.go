package policy

import (
	"context"
	"errors"
	"math"
	"testing"
	"testing/synctest"
	"time"
)

func example() (Task, Authority) {
	task := Task{Target: Target{"board", "player", "door", "hero"}, Mode: Autonomous,
		Allowed: all, Limits: Limits{Duration: time.Minute, Turns: 2, Calls: 1, SpendMicros: 100}}
	return task, Authority{Target: task.Target, Mode: task.Mode, Allowed: all, Read: true, Write: true}
}

func start(t *testing.T, task Task, local Actions, a *Authority) *Run {
	t.Helper()
	r, err := New(task, local, func(context.Context) (Authority, error) { return *a, nil })
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func check(t *testing.T, r *Run, op Operation, want error) {
	t.Helper()
	calls := 0
	err := r.Dispatch(t.Context(), op, func(context.Context) error { calls++; return nil })
	if !errors.Is(err, want) || (want == nil && calls != 1) || (want != nil && calls != 0) {
		t.Fatalf("got %v and %d dispatches, want %v", err, calls, want)
	}
}

func TestInvalidTask(t *testing.T) {
	for _, change := range []func(*Task){
		func(t *Task) { t.Target.Account = "" },
		func(t *Task) { t.Mode = "tips" },
		func(t *Task) { t.Allowed = 0 },
		func(t *Task) { t.Allowed |= 1 << 15 },
		func(t *Task) { t.Limits.Duration = 0 },
		func(t *Task) { t.Limits.UntilCanceled = true },
		func(t *Task) { t.Limits.Calls = -1 },
		func(t *Task) { t.Limits.Turns = -1 },
		func(t *Task) { t.Limits.MinHealth = -1 },
		func(t *Task) { t.Limits.SpendMicros = -1 },
		func(t *Task) { t.Limits.Reserves = map[string]int{"gold": -1} },
	} {
		task, a := example()
		change(&task)
		if _, err := New(task, all, func(context.Context) (Authority, error) { return a, nil }); err == nil {
			t.Errorf("accepted %+v", task)
		}
	}
}

func TestExplicitConsent(t *testing.T) {
	for _, flag := range []Actions{Register, PublicSpeech, PvP, Gift, Purchase, Image} {
		task, a := example()
		op := Operation{Play | flag, Cost{Known: true}}
		check(t, start(t, task, all&^flag, &a), op, ErrDenied)
		r := start(t, task, all, &a)
		check(t, r, op, nil)
		a.Allowed &^= flag
		check(t, r, op, ErrDenied)
		a.Allowed = all
		task.Allowed &^= flag
		check(t, start(t, task, all, &a), op, ErrDenied)
	}
	task, a := example()
	r := start(t, task, all, &a)
	for _, flag := range []Actions{0, 1 << 15, Play | 1<<15, Infer | Observe} {
		check(t, r, Operation{flag, Cost{Known: true}}, ErrDenied)
	}
	task.Mode, a.Mode = Shared, Shared
	r = start(t, task, all, &a)
	op := Operation{Play, Cost{Known: true}}
	check(t, r, op, nil)
	a.Mode = "tips"
	check(t, r, op, ErrDenied)
	a.Mode = Shared
	a.Target.Character = "other"
	check(t, r, op, ErrDenied)
}

func TestPaidInformation(t *testing.T) {
	task, a := example()
	scan := Operation{Observe, Cost{Known: true, Turns: 1}}
	check(t, start(t, task, Observe, &a), scan, ErrDenied)
	r := start(t, task, all, &a)
	a.Write = false
	check(t, r, scan, ErrDenied)
	check(t, r, Operation{Observe, Cost{Known: true}}, nil)
	a.Write = true
	a.Read = false
	check(t, r, Operation{Observe, Cost{Known: true}}, ErrDenied)
	a.Read = true
	a.Turns = new(int)
	check(t, r, scan, ErrLimit)
	*a.Turns = 3
	check(t, r, scan, nil)
	check(t, r, scan, nil)
	check(t, r, scan, ErrLimit)
}

func TestReserves(t *testing.T) {
	task, a := example()
	task.Limits.MinHealth = 5
	task.Limits.Reserves = map[string]int{"gold": 10}
	r := start(t, task, all, &a)
	delete(task.Limits.Reserves, "gold")
	op := Operation{Play, Cost{Known: true, Health: 5, Resources: map[string]int{"gold": 3}}}
	check(t, r, op, ErrReserve)
	hp := 9
	a.Health = &hp
	check(t, r, op, ErrReserve)
	a.Resources = map[string]int{"gold": 13}
	check(t, r, op, ErrReserve)
	hp = 10
	check(t, r, op, nil)
	a.Resources["gold"] = 12
	check(t, r, op, ErrReserve)
	a.Resources["gold"] = math.MaxInt
	op.Cost.Resources["gold"] = math.MaxInt
	check(t, r, op, ErrReserve)
	op.Cost.Resources = map[string]int{"food": 1}
	check(t, r, op, ErrReserve)
}

func TestCostAndModelLimits(t *testing.T) {
	task, a := example()
	r := start(t, task, all, &a)
	for _, c := range []Cost{{}, {Known: true, Turns: -1}, {Known: true, Health: -1}, {Known: true, Resources: map[string]int{"gold": -1}}, {Known: true, SpendMicros: -1}} {
		check(t, r, Operation{Infer, c}, ErrCost)
	}
	op := Operation{Infer, Cost{Known: true, SpendMicros: 60}}
	lost := errors.New("lost response")
	if err := r.Dispatch(t.Context(), op, func(context.Context) error { return lost }); !errors.Is(err, lost) {
		t.Fatal(err)
	}
	check(t, r, Operation{Infer, Cost{Known: true}}, ErrLimit)
	task.Limits.Calls = 3
	r = start(t, task, all, &a)
	check(t, r, op, nil)
	check(t, r, op, ErrLimit)
	op.Cost.SpendMicros = 40
	check(t, r, op, nil)
	op.Cost.SpendMicros = 1
	check(t, r, op, ErrLimit)
}

func TestDeadlineAndOverlap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		task, a := example()
		op := Operation{Play, Cost{Known: true}}
		r := start(t, task, all, &a)
		err := r.Dispatch(t.Context(), op, func(ctx context.Context) error {
			check(t, r, op, ErrBusy)
			<-ctx.Done()
			return ctx.Err()
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		check(t, r, op, context.DeadlineExceeded)
		r, err = New(task, all, func(ctx context.Context) (Authority, error) {
			<-ctx.Done()
			return a, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		check(t, r, op, context.DeadlineExceeded)
	})
}

func TestInferenceByCalls(t *testing.T) {
	task, a := example()
	task.Limits.AllowUnpricedInference = true
	if _, err := New(task, all, func(context.Context) (Authority, error) { return a, nil }); err == nil {
		t.Fatal("allowed unpriced calls with a currency limit")
	}
	task.Limits.SpendMicros = 0
	r := start(t, task, all, &a)
	check(t, r, Operation{Action: Play}, ErrCost)
	check(t, r, Operation{Action: Infer, Cost: Cost{Turns: 1}}, ErrCost)
	check(t, r, Operation{Action: Infer}, nil)
	check(t, r, Operation{Action: Infer}, ErrLimit)
}

func TestRunUntilCanceled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		task, a := example()
		task.Limits.Duration, task.Limits.UntilCanceled = 0, true
		r := start(t, task, all, &a)
		time.Sleep(4 * time.Minute)
		op := Operation{Action: Play, Cost: Cost{Known: true, Turns: 1}}
		check(t, r, op, nil)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		err := r.Dispatch(ctx, op, func(context.Context) error {
			t.Fatal("dispatched after cancellation")
			return nil
		})
		if !errors.Is(err, context.Canceled) || r.TurnsLeft() != 1 {
			t.Fatal(err, r.TurnsLeft())
		}
	})
}
