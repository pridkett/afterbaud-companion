package outbox

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/report"
)

const day = "2026-12-17"

type current = link.Activity

type board struct {
	current
	denied, busy, offline bool
	calls                 int
	result                string
	after                 func()
}

func (b *board) Identity() (string, string) { return "board", "player" }
func (b *board) RefreshGrant(context.Context, string) (bool, bool, error) {
	return true, !b.denied, nil
}
func (b *board) Presence(context.Context, string) (link.Seats, error) {
	return link.Seats{Console: b.busy}, nil
}
func (b *board) ReportGame(_ context.Context, c report.Checkout) (bool, error) {
	b.calls++
	if b.after != nil {
		b.after()
	}
	switch b.result {
	case "before":
		return false, errors.New("private transport failure")
	case "reject":
		return false, nil
	}
	b.Reports = append(b.Reports, link.Report{Checkout: c, At: time.Now()})
	if b.result == "after" {
		return false, errors.New("private transport failure")
	}
	return true, nil
}

func (b *board) Activity(_ context.Context, _ string, date string) (link.Activity, error) {
	if b.offline {
		return link.Activity{}, errors.New("private activity failure")
	}
	if date == day {
		return link.Activity{Day: day, Played: true, Reports: b.Reports}, nil
	}
	return b.current, nil
}

func fixture(t *testing.T) (*board, profile.Profile, report.Visit) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	p := profile.Profile{Endpoint: "https://test.invalid", BoardID: "board", AccountID: "player", KeyRef: "env:PLAYER", Games: []string{"pit"}}
	b := &board{current: current{Day: day, Played: true}}
	return b, p, report.Visit{Game: "pit", Day: day, Status: "finished"}
}

func approve(t *testing.T, p profile.Profile, id string, v report.Visit) {
	t.Helper()
	if err := report.Save(p, id, v, report.File); err != nil {
		t.Fatal(err)
	}
}

func TestReconcile(t *testing.T) {
	for _, scenario := range []string{"exact", "same summary", "duplicate", "prior changed", "offline", "midnight"} {
		t.Run(scenario, func(t *testing.T) {
			b, p, v := fixture(t)
			b.result = "after"
			approve(t, p, "a", v)
			// Preexisting identical checkout must never count as a new receipt.
			plan, _ := v.Build(1)
			b.Reports = []link.Report{{Checkout: plan.Parts[0], At: time.Now()}}
			ctx := t.Context()
			if s, err := Submit(ctx, b, p, "a"); err == nil || s.Filed != 0 || s.Reason != unknown {
				t.Fatal(s, err)
			}
			approve(t, p, "b", v)
			if _, err := Submit(ctx, b, p, "b"); err == nil || b.calls != 1 {
				t.Fatal("competing visit", err)
			}
			want := 1
			switch scenario {
			case "same summary":
				other := b.Reports[1]
				zero := 0
				other.Turns = &zero
				b.Reports = append(b.Reports, other)
			case "duplicate":
				b.Reports = append(b.Reports, b.Reports[1])
				want = 0
			case "prior changed":
				b.Reports[0].Summary = "changed"
				want = 0
			case "offline":
				b.offline = true
				want = 0
			case "midnight":
				b.Day = "2026-12-18"
			}
			b.denied = true // read-only reconciliation
			if s, err := Reconcile(ctx, b, p, "a"); (err == nil) != (want == 1) || s.Filed != want {
				t.Fatal(s, err)
			}
			b.denied = false
			if s, err := Retry(ctx, b, p, "a"); (err == nil) != (want == 1) || s.Filed != want || b.calls != 1 {
				t.Fatal(s, err, b.calls)
			}
			if s, err := Review(p, "a"); err != nil || s.Filed != want || strings.Contains(s.Reason, "private") {
				t.Fatal(s, err)
			}
		})
	}
}

func TestExplicitRetry(t *testing.T) {
	b, p, v := fixture(t)
	b.result = "before"
	approve(t, p, "a", v)
	ctx := t.Context()
	for range 2 {
		if s, err := Submit(ctx, b, p, "a"); err == nil || s.Reason != unknown || b.calls != 1 {
			t.Fatal(s, err)
		}
	}
	b.result = ""
	if s, err := Retry(ctx, b, p, "a"); err != nil || s.Filed != 1 || b.calls != 2 || len(b.Reports) != 1 {
		t.Fatal(s, err)
	}
}

func TestGates(t *testing.T) {
	for _, scenario := range []string{"grant", "session", "gameplay", "blocked", "midnight", "unknown day", "preview", "reject"} {
		t.Run(scenario, func(t *testing.T) {
			b, p, v := fixture(t)
			policy := report.File
			reason := ""
			switch scenario {
			case "grant":
				b.denied = true
				reason = "write grant"
			case "session":
				b.busy = true
				reason = "session closed"
			case "gameplay":
				v.Status = "paused"
				b.Played = false
				reason = "no gameplay"
			case "blocked":
				v.Status = "blocked"
				b.Played = false
			case "midnight":
				b.Day = "2026-12-18"
				reason = rollover
			case "unknown day":
				v.Day = ""
				reason = "missing visit"
			case "preview":
				policy = report.Preview
				reason = "approval"
			case "reject":
				b.result = "reject"
				reason = "rejected"
			}
			if err := report.Save(p, "a", v, policy); err != nil {
				t.Fatal(err)
			}
			s, err := Submit(t.Context(), b, p, "a")
			if (err == nil) != (reason == "") || !strings.Contains(s.Reason, reason) {
				t.Fatal(s, err)
			}
			if reason != "" && (s.Filed != 0 || b.calls != 0 && scenario != "reject") {
				t.Fatal(s, b.calls)
			}
			if got, err := Review(p, "a"); err != nil || got != s {
				t.Fatal(got, err)
			}
		})
	}
}

func TestMultiPart(t *testing.T) {
	for _, scenario := range []string{"success", "quota", "rollover"} {
		t.Run(scenario, func(t *testing.T) {
			b, p, v := fixture(t)
			v.Status = "paused"
			for range 240 {
				v.Problems = append(v.Problems, report.Problem{Tool: "console_input", Action: "send input", Expected: "ready prompt", Observed: "unexpected prompt"})
			}
			approve(t, p, "a", v)
			ctx := t.Context()
			b.after = func() {
				if _, err := Review(p, "a"); err == nil {
					t.Fatal("concurrent ledger open")
				}
			}
			want := 2
			switch scenario {
			case "quota":
				b.Reports = make([]link.Report, 31)
				want = 1
			case "rollover":
				b.after = func() { b.Day = "2026-12-18" }
				want = 1
			}
			for range 2 {
				s, err := Submit(ctx, b, p, "a")
				if (err == nil) != (want == 2) || s.Total != 2 || s.Filed != want || b.calls != want {
					t.Fatal(s, err, b.calls)
				}
				if scenario == "quota" && s.Reason != quota {
					t.Fatal(s)
				}
				if scenario == "rollover" && s.Reason != rollover {
					t.Fatal(s)
				}
			}
			got, _, err := report.Load(p, "a")
			if err != nil || len(got.Problems) != 240 {
				t.Fatal("evidence missing", err)
			}
		})
	}
}

func TestSnapshotDuringCheckout(t *testing.T) {
	b, p, v := fixture(t)
	approve(t, p, "a", v)
	b.after = func() {
		if s, err := Snapshot(p, "a"); err != nil || s.Filed != 0 || s.Total != 1 || s.Reason != unknown {
			t.Fatal(s, err)
		}
	}
	if _, err := Submit(t.Context(), b, p, "a"); err != nil {
		t.Fatal(err)
	}
	if s, err := Snapshot(p, "a"); err != nil || s.Filed != 1 {
		t.Fatal(s, err)
	}
}
