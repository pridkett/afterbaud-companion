package report

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"afterbaud-companion/internal/profile"
)

func TestBoardContract(t *testing.T) {
	c := Checkout{Game: "thepit-go", Status: "finished", Summary: strings.Repeat("🌱", 60), Harness: strings.Repeat("é", 40), Model: strings.Repeat("字", 33) + "a", Feedback: strings.Repeat("🌱", 4096), Turns: new(999999999)}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []func(*Checkout){
		func(c *Checkout) { c.Summary += "a" },
		func(c *Checkout) { c.Harness += "a" },
		func(c *Checkout) { c.Model += "a" },
		func(c *Checkout) { c.Feedback += "a" },
		func(c *Checkout) { c.Status = "played" },
		func(c *Checkout) { c.Turns = new(-1) },
		func(c *Checkout) { c.Turns = new(1000000000) },
		func(c *Checkout) { c.Game = "@board" },
		func(c *Checkout) { c.Summary = "" },
		func(c *Checkout) { c.Summary = "untrimmed " },
		func(c *Checkout) { c.Harness = "\n" },
		func(c *Checkout) { c.Model = "ab\tcd" },
		func(c *Checkout) { c.Feedback = " \t\r\n" },
	} {
		bad := c
		invalid(&bad)
		if err := bad.Validate(); err == nil {
			t.Fatal("accepted invalid field")
		}
	}
	for _, s := range []string{"\x1b", "\x7f", "\xff", "\u2028", "\u2029", "\u200e", "\r"} {
		bad := c
		bad.Summary = "a" + s + "b"
		if bad.Validate() == nil {
			t.Errorf("accepted summary with %q", s)
		}
		bad = c
		bad.Feedback = "a" + s + "b"
		if bad.Validate() == nil {
			t.Errorf("accepted feedback with %q", s)
		}
	}
	c.Feedback = "1. test\r\n\tsecond line\n"
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestQuietCheckout(t *testing.T) {
	for _, status := range []string{"finished", "paused", "blocked"} {
		v := Visit{Game: "pit", Status: status}
		plan, err := v.Build(1)
		if err != nil || len(plan.Parts) != 1 || plan.Pending != 0 {
			t.Fatal(plan, err)
		}
		data, _ := json.Marshal(plan.Parts[0])
		if strings.Contains(string(data), "feedback") || strings.Contains(string(data), "turns_remaining") || plan.Parts[0].Status != status {
			t.Fatal(string(data))
		}
		v.Turns = new(0)
		plan, err = v.Build(1)
		if err != nil {
			t.Fatal(err)
		}
		*v.Turns = 9
		data, _ = json.Marshal(plan.Parts[0])
		if !strings.Contains(string(data), `"turns_remaining":0`) {
			t.Fatal(string(data))
		}
		if plan, err = v.Build(0); err != nil || len(plan.Parts) != 0 || plan.Pending != 1 {
			t.Fatal(plan, err)
		}
	}
}

func example() Problem {
	return Problem{Tool: "console_input", Action: "send input", Expected: "ready prompt", Observed: "stale step", Previous: []string{"2026-12-16", "2026-12-15", "2026-12-16"}}
}

func TestRecordRepeatAndPrivacy(t *testing.T) {
	v := Visit{Game: "pit", Status: "paused", Day: "2026-12-17"}
	p := example()
	if err := v.Record(p); err != nil {
		t.Fatal(err)
	}
	p.Previous[0] = "private"
	plan, err := v.Build(1)
	if err != nil || plan.Parts[0].Feedback != "1. console_input, send input. Expected ready prompt. Observed stale step. Still happens, reported 2026-12-15, 2026-12-16." {
		t.Fatal(plan, err)
	}
	for _, canary := range []string{"send troops CANARY", "private message CANARY", "CANARY@example.invalid", "position 42,7 CANARY", "Bearer CANARY", "session_id=CANARY", "2026-02-31"} {
		for _, set := range []func(*Problem){
			func(p *Problem) { p.Action = canary },
			func(p *Problem) { p.Expected = canary },
			func(p *Problem) { p.Observed = canary },
			func(p *Problem) { p.Tool = canary },
			func(p *Problem) { p.Previous = []string{canary} },
		} {
			bad := example()
			set(&bad)
			if err := v.Record(bad); err == nil || strings.Contains(err.Error(), canary) || len(v.Problems) != 1 {
				t.Fatal("leaked invalid observation")
			}
			if plan, err := (Visit{Game: "pit", Status: "paused", Problems: []Problem{bad}}).Build(1); err == nil || strings.Contains(err.Error(), canary) || len(plan.Parts) > 0 {
				t.Fatal("unsafe preview")
			}
		}
	}
}

func TestQuotaAndPersistence(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p := profile.Profile{Endpoint: "https://example.invalid/mcp", BoardID: "north", AccountID: "one", KeyRef: "env:UNSET", Games: []string{"pit"}}
	v := Visit{Game: "pit", Status: "paused", Harness: "Afterbaud Companion", Model: "local/test:2"}
	var lines []string
	for i := 1; i <= 400; i++ {
		issue := example()
		if err := v.Record(issue); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, issue.line(i))
	}
	for _, bad := range []int{-1, 33} {
		if _, err := v.Build(bad); err == nil {
			t.Fatal("bad quota")
		}
	}
	first, err := v.Build(1)
	if err != nil || len(first.Parts) != 1 || first.Pending < 1 {
		t.Fatal("expected deferred evidence", err)
	}
	if err := Save(p, "one", v, Preview); err != nil {
		t.Fatal(err)
	}
	if err := Save(p, "one", Visit{Game: "pit", Status: "finished"}, File); err == nil {
		t.Fatal("overwrote visit")
	}
	if err := Approve(p, "one"); err != nil {
		t.Fatal(err)
	}
	got, policy, err := Load(p, "one")
	if err != nil || policy != File || !reflect.DeepEqual(got, v) {
		t.Fatal("lost evidence", err)
	}
	all, err := got.Build(DailyLimit)
	if err != nil || all.Pending != 0 || len(all.Parts) != first.Pending+1 || !reflect.DeepEqual(first.Parts[0], all.Parts[0]) {
		t.Fatal("unstable parts", err)
	}
	var actual []string
	for _, part := range all.Parts {
		if err := part.Validate(); err != nil {
			t.Fatal(err)
		}
		actual = append(actual, strings.Split(part.Feedback, "\n")...)
	}
	if !reflect.DeepEqual(lines, actual) {
		t.Fatal("split or lost an observation")
	}
	other := p
	other.AccountID = "two"
	if _, _, err := Load(other, "one"); err == nil {
		t.Fatal("wrong account")
	}
	other = p
	other.Games = []string{"lord"}
	if _, _, err := Load(other, "one"); err == nil {
		t.Fatal("disabled game")
	}
	path, _, _ := location(p, "one")
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(p, "one"); err == nil {
		t.Fatal("insecure draft")
	}
}
