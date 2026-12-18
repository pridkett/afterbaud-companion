package shift

import (
	"fmt"
	"strings"
	"time"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/report"
)

// A retest observes one expected result within this job. It has no
// capability to request an action, change the plan or spend a turn.
type retest struct {
	link.Issue
	day string
}

func matches(i link.Issue, p report.Problem) bool {
	return i.Tool == p.Tool && i.Action == p.Action && i.Expected == p.Expected && i.Observed == p.Observed
}

func (c retest) label() string {
	return fmt.Sprintf("Retest %s (%s, expected %s, observed %s). Reported on %s. Fix notice %s.",
		c.Tool, c.Action, c.Expected, c.Observed, c.ReportDay, c.Fix.UTC().Format(time.RFC3339Nano))
}

const recovered = " Verified recovery for this operation. Workaround retired."

func propose(h link.History, notes string) *retest {
	var best *retest
	for _, item := range h.Issues {
		if item.Fix.IsZero() || !item.Fix.After(item.Latest) {
			continue
		}
		c := retest{item, h.Day}
		// A private note can suppress a redundant proposal. It never
		// establishes a board report or a successful operation.
		if strings.Contains(notes, c.label()+recovered) {
			continue
		}
		if best == nil || c.Fix.After(best.Fix) {
			best = &c
		}
	}
	return best
}

func (c *retest) assess(r Result, v report.Visit) string {
	if c == nil {
		for _, p := range v.Problems {
			if len(p.Previous) > 0 {
				return fmt.Sprintf("Board day %s. %s on %s recurred after report on %s. Review workaround.", v.Day, p.Observed, p.Tool, p.Previous[0])
			}
		}
		return ""
	}
	prefix := "Board day " + c.day + ". " + c.label()
	for _, p := range v.Problems {
		if matches(c.Issue, p) {
			return prefix + " Recurred. Keep workaround."
		}
	}
	if r.Status == "finished" && r.Console.Reason == console.Completed && !r.Console.Pending && r.Console.Closed && len(v.Problems) == 0 && c.confirmed(r.Console) {
		return prefix + recovered
	}
	return prefix + " Recovery unverified. Keep workaround."
}

func (c retest) confirmed(r console.Result) bool {
	switch c.Tool {
	case "open_console":
		return c.Action == "open console" && c.Expected == "ready prompt" && r.OpenReady
	case "console_input":
		return c.Action == "send input" && c.Expected == "ready prompt" && r.InputReady
	case "close_console":
		return c.Action == "close console" && c.Expected == "seat released" && r.CloseAck
	case "afterbaud_game_presence":
		return c.Action == "check seat" && c.Expected == "seat availability" && r.OpenReady
	case "status":
		return c.Action == "read state" && c.Expected == "current state" && r.StateRead
	case "action":
		return c.Action == "submit action" && c.Expected == "action receipt" && r.ActionAck
	}
	return false
}
