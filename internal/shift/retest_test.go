package shift

import (
	"context"
	"strings"
	"testing"
	"time"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/notebook"
	"afterbaud-companion/internal/report"
)

type retestBoard struct {
	*fixture
	history link.History
}

func (b retestBoard) CheckIn(context.Context, string) (link.History, error) { return b.history, nil }

func (b retestBoard) Activity(context.Context, string, string) (link.Activity, error) {
	return link.Activity{Day: b.history.Day, Played: !b.blocked}, nil
}

func TestRetestDuringAuthorizedVisit(t *testing.T) {
	b, p, o := seed(t)
	b.blocked = true
	h := link.History{Day: "2026-12-15"}
	board := retestBoard{b, h}
	first, err := Play(t.Context(), board, p, o, nil)
	if err == nil || first.Report != "checkout verified" || len(b.reports) != 1 {
		t.Fatal(first, err)
	}
	problem, ok := report.ParseProblem(b.reports[0].Feedback)
	if !ok || problem.Tool != "open_console" || problem.Observed != "access denied" {
		t.Fatal(problem)
	}
	problem.Previous = []string{h.Day}
	at := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	board.history = link.History{Day: "2026-12-17", Issues: []link.Issue{{Problem: problem, ReportDay: h.Day, Latest: at, Fix: at.Add(time.Hour)}}}
	o.File = false
	proposals := 0
	o.Propose = func(s string) error {
		proposals++
		if b.seat || len(b.keys) > 0 || !strings.Contains(s, "Fix notice") {
			t.Fatal("late proposal", s)
		}
		return nil
	}
	repeat, err := Play(t.Context(), board, p, o, nil)
	if err == nil || !strings.Contains(repeat.Recap, "Recurred") || b.keys != "" {
		t.Fatal(repeat, err)
	}
	v, policy, err := report.Load(p, repeat.ID)
	plan, buildErr := v.Build(1)
	if err != nil || buildErr != nil || policy != report.Preview || !strings.Contains(plan.Parts[0].Feedback, "Still happens, reported 2026-12-15.") {
		t.Fatal(plan, err, buildErr)
	}
	b.blocked = false
	o.Heal = false
	win := panel("town", 8, 30, 8)
	win.Notice = "Victory over Robber! +10 gp"
	b.panels = append(b.panels, win, panel("deposit", 8, 30, 8), panel("deposit", 8, 0, 38), panel("town", 8, 0, 38))
	good, err := Play(t.Context(), board, p, o, nil)
	if err != nil || !strings.Contains(good.Recap, recovered) || b.keys != "AAA+AQ" || good.Calls != 0 || len(b.reports) != 1 || proposals != 2 {
		t.Fatal(good, err, b.keys, proposals)
	}
	book, err := notebook.Open(p, o.Game, o.Character)
	if err != nil {
		t.Fatal(err)
	}
	n, err := book.Read()
	if err != nil || !strings.Contains(n.Issues, "Recurred") || !strings.Contains(n.Issues, recovered) || propose(board.history, n.Issues) != nil {
		t.Fatal(n.Issues, err)
	}
	v, _, err = report.Load(p, good.ID)
	if err != nil || len(v.Problems) != 0 {
		t.Fatal(v, err)
	}
}

func TestRetestNeedsPositiveReceipt(t *testing.T) {
	c := &retest{Issue: link.Issue{Problem: report.Problem{Tool: "close_console", Action: "close console", Expected: "seat released", Observed: "unknown error"}}}
	r := Result{Status: "finished", Console: console.Result{Reason: console.Completed, Closed: true, Steps: 1}}
	if !strings.Contains(c.assess(r, report.Visit{}), "Recovery unverified") {
		t.Fatal("terminal frame mistaken for a close")
	}
	r.Console.CloseAck = true
	if !strings.Contains(c.assess(r, report.Visit{}), recovered) {
		t.Fatal("missed explicit close")
	}
	r.Console.Pending = true
	if strings.Contains(c.assess(r, report.Visit{}), recovered) {
		t.Fatal("pending action treated as recovery")
	}
}

func TestRecurrenceMatchesOnlyFailedOperation(t *testing.T) {
	p := report.Problem{Tool: "console_input", Action: "send input", Expected: "ready prompt", Observed: "unknown error", Previous: []string{"2026-12-15"}}
	h := link.History{Day: "2026-12-17", Issues: []link.Issue{{Problem: p}}}
	s := session{opts: Options{Game: "thepit"}}
	s.result.Console = console.Result{Steps: 1, Problems: []string{"close: save_error", "close failed"}}
	v, err := s.visit(h)
	if err != nil || len(v.Problems) != 1 || v.Problems[0].Tool != "close_console" || len(v.Problems[0].Previous) != 0 {
		t.Fatal("close misreported as input failure", v, err)
	}
	s.result.Console = console.Result{InputAttempted: true, Problems: []string{console.Refused}}
	v, err = s.visit(h)
	if err != nil || len(v.Problems) != 1 || v.Problems[0].Tool != "console_input" || len(v.Problems[0].Previous) != 0 {
		t.Fatal("different error counted as recurrence", v, err)
	}
}
