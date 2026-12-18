package night

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/service"
	"afterbaud-companion/internal/shift"
)

func TestDailyClock(t *testing.T) {
	for _, tt := range []struct{ label, at, utc, last, want string }{
		{"midnight", "00:00", "2026-01-02T04:59:59Z", "2026-01-01", ""},
		{"midnight due", "00:00", "2026-01-02T05:00:00Z", "2026-01-01", "2026-01-02"},
		{"missing hour", "02:30", "2026-03-08T07:00:00Z", "", "2026-03-08"},
		{"first hour", "01:30", "2026-11-01T05:30:00Z", "", "2026-11-01"},
		{"repeated hour", "01:30", "2026-11-01T06:30:00Z", "2026-11-01", ""},
		{"missed days", "04:20", "2026-12-17T15:30:00Z", "2026-12-12", "2026-12-17"},
		{"rollback", "04:20", "2026-12-16T15:30:00Z", "2026-12-17", ""},
	} {
		s, err := Daily("America/New_York", tt.at)
		if err != nil {
			t.Fatal(err)
		}
		now, err := time.Parse(time.RFC3339, tt.utc)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.Due(now, tt.last); got != tt.want {
			t.Errorf("%s got %q", tt.label, got)
		}
	}
	for _, zone := range []string{"", "Local", "missing"} {
		if _, err := Daily(zone, "01:23"); err == nil {
			t.Fatal("accepted zone", zone)
		}
	}
	if _, err := Daily("UTC", "25:10"); err == nil {
		t.Fatal("invalid clock accepted")
	}
}

type fake struct {
	shift.Board
	day              string
	busy             int
	terminal, active bool
	now              time.Time
	games            []string
}

func (f *fake) BoardDay(context.Context, string) (string, error) { return f.day, nil }

func (f *fake) Presence(_ context.Context, game string) (link.Seats, error) {
	if game == "thepit" && f.busy > 0 {
		f.busy--
		return link.Seats{Occupied: true}, nil
	}
	return link.Seats{Terminal: f.terminal}, nil
}

func fixture(t *testing.T) (runner, *fake) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	p := profile.Profile{BoardID: "board", AccountID: "account", Games: []string{"thepit", "lord"}}
	plan := Plan{Player: p, Digest: "one", Jobs: []shift.Options{{Game: "thepit", Deterministic: true}, {Game: "lord", Deterministic: true}}}
	f := &fake{day: "2026-01-01", now: time.Unix(0, 0)}
	r := runner{Plan: plan, board: f, now: func() time.Time { return f.now }}
	r.wait = func(ctx context.Context, d time.Duration) error {
		if f.active {
			t.Fatal("waited on a console")
		}
		f.now = f.now.Add(d)
		return nil
	}
	r.play = func(ctx context.Context, _ shift.Board, p profile.Profile, o shift.Options, _ *model.Router) (shift.Result, error) {
		if err := o.Started(o.Game); err != nil {
			return shift.Result{}, err
		}
		f.active = true
		defer func() { f.active = false }()
		if err := o.BeforeAction(ctx); err != nil {
			t.Fatal(err)
		}
		if o.BoardDay != f.day {
			t.Fatal("wrong board day")
		}
		f.games = append(f.games, o.Game)
		return shift.Result{ID: o.Game, Status: "finished", Report: "checkout saved for preview", Console: console.Result{Closed: true}}, nil
	}
	return r, f
}

func TestBusyThenRestart(t *testing.T) {
	r, f := fixture(t)
	f.busy = 1
	ctx := t.Context()
	if err := r.run(ctx, "2026-01-02"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.games, []string{"lord", "thepit"}) || f.now.Unix() != 30 {
		t.Fatal(f.games, f.now)
	}
	first, _ := Read(r.Player)
	if err := r.run(ctx, ""); err != nil {
		t.Fatal(err)
	}
	again, _ := Read(r.Player)
	if len(f.games) != 2 || first.ID == "" || again.ID != first.ID {
		t.Fatal("duplicate visit after restart")
	}
	r.Digest = "changed"
	if err := r.run(ctx, ""); err == nil {
		t.Fatal("replaced plan")
	}
	f.day = "2025-12-31"
	if err := r.run(ctx, ""); err == nil {
		t.Fatal("accepted earlier board day")
	}
	f.day = "2026-01-02"
	if err := r.run(ctx, "2026-01-03"); err != nil {
		t.Fatal(err)
	}
	if len(f.games) != 4 {
		t.Fatal("next day not eligible")
	}
}

func TestBoundedBackoff(t *testing.T) {
	r, f := fixture(t)
	f.busy = 50
	if err := r.run(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	s, _ := Read(r.Player)
	if f.now.Unix() != 90 || s.Jobs[0].State != "skipped" || !slices.Equal(f.games, []string{"lord"}) {
		t.Fatal(s, f.now)
	}
}

func TestManualHandoff(t *testing.T) {
	r, f := fixture(t)
	ctx := t.Context()
	f.terminal = true
	if !errors.Is(r.run(ctx, ""), ErrPaused) {
		t.Fatal("missed terminal")
	}
	f.terminal = false
	if !errors.Is(r.run(ctx, ""), ErrPaused) || len(f.games) > 0 {
		t.Fatal("automatic re-entry")
	}
	if err := Control(r.Player, "skip", "thepit"); err != nil {
		t.Fatal(err)
	}
	if err := Control(r.Player, "resume", ""); err != nil {
		t.Fatal(err)
	}
	if err := r.run(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.games, []string{"lord"}) {
		t.Fatal(f.games)
	}
}

func TestPauseAtNextBoundary(t *testing.T) {
	r, _ := fixture(t)
	r.play = func(ctx context.Context, _ shift.Board, p profile.Profile, o shift.Options, _ *model.Router) (shift.Result, error) {
		if err := o.Started("attempt"); err != nil {
			t.Fatal(err)
		}
		if err := Control(p, "pause", ""); err != nil {
			t.Fatal(err)
		}
		if err := o.BeforeAction(ctx); !errors.Is(err, ErrPaused) {
			t.Fatal("action after pause")
		}
		if Control(p, "resume", "") == nil {
			t.Fatal("resumed before release")
		}
		return shift.Result{ID: "attempt", Status: "paused", Unconfirmed: true, Console: console.Result{Closed: true}}, ErrPaused
	}
	if !errors.Is(r.run(t.Context(), ""), ErrPaused) {
		t.Fatal("ignored pause")
	}
	if Control(r.Player, "resume", "") == nil {
		t.Fatal("ignored unconfirmed report")
	}
	s, _ := Read(r.Player)
	if s.Jobs[1].State != "queued" {
		t.Fatal("started next game")
	}
}

func TestHelperQuestionHasPriority(t *testing.T) {
	r, f := fixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ready := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- service.Run(ctx, r.ProfileName, func(ctx context.Context, status func(string)) error {
			status("thinking")
			close(ready)
			<-ctx.Done()
			return ctx.Err()
		})
	}()
	select {
	case <-ready:
	case err := <-done:
		t.Fatal(err)
	}
	err := r.run(ctx, "")
	cancel()
	<-done
	if !errors.Is(err, ErrPaused) || len(f.games) != 0 {
		t.Fatal("started over a private question", err)
	}
}
