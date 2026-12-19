package report

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Problem is an adapter's classification of one incident. Previous holds
// confirmed board report dates for the same problem on this installation.
type Problem struct {
	Tool     string   `json:"tool"`
	Action   string   `json:"action"`
	Expected string   `json:"expected"`
	Observed string   `json:"observed"`
	Previous []string `json:"previous,omitempty"`
}

// Visit belongs to one game session. Only use operator-supplied public
// software identifiers for Harness and Model. Leave unknown fields empty.
type Visit struct {
	Stop       string    `json:"stop,omitempty"`
	Objectives *int      `json:"objectives,omitempty"`
	Day        string    `json:"day,omitempty"`
	Game       string    `json:"game"`
	Status     string    `json:"status"`
	Turns      *int      `json:"turns_remaining,omitempty"`
	Harness    string    `json:"harness,omitempty"`
	Model      string    `json:"model,omitempty"`
	Problems   []Problem `json:"problems,omitempty"`
}

// Restrict observations to known public facts. Adding an adapter may add
// vocabulary, but cannot expose arbitrary error details from a peer.
var (
	tools    = strings.Fields("afterbaud_game_presence afterbaud_list_games afterbaud_get_permissions open_console console_input console_view close_console status action")
	actions  = []string{"check access", "check seat", "open console", "read state", "send input", "submit action", "request image", "save", "close console"}
	expected = []string{"access decision", "seat availability", "ready prompt", "current state", "input accepted", "action receipt", "image", "save confirmed", "seat released"}
	observed = []string{"access denied", "seat busy", "world_busy", "missing tool", "schema mismatch", "stale step", "stale revision", "unexpected prompt", "unexpected confirmation", "ignored input", "repeated refusal", "missing instructions", "incomplete reply", "oversized reply", "no receipt", "receipt after retry", "unchanged turn counter", "timeout", "HTTP 429", "HTTP 503", "HTTP 529", "unknown error"}
)

func (p Problem) validate() error {
	if !slices.Contains(tools, p.Tool) || !slices.Contains(actions, p.Action) || !slices.Contains(expected, p.Expected) || !slices.Contains(observed, p.Observed) {
		return errors.New("use only public tool, action, expected and observed labels from docs/REPORT.md")
	}
	if len(p.Previous) > 30 {
		return errors.New("use at most 30 previous board dates")
	}
	for _, day := range p.Previous {
		if _, err := time.Parse(time.DateOnly, day); err != nil {
			return errors.New("invalid previous report date")
		}
	}
	return nil
}

// Record captures a problem at the time it occurs, before another action.
func (v *Visit) Record(p Problem) error {
	if err := p.validate(); err != nil {
		return err
	}
	p.Previous = slices.Clone(p.Previous)
	v.Problems = append(v.Problems, p)
	return nil
}

func (p Problem) line(n int) string {
	line := fmt.Sprintf("%d. %s, %s. Expected %s. Observed %s.", n, p.Tool, p.Action, p.Expected, p.Observed)
	if len(p.Previous) > 0 {
		dates := slices.Clone(p.Previous)
		slices.Sort(dates)
		line += " Still happens, reported " + strings.Join(slices.Compact(dates), ", ") + "."
	}
	return line
}

var checkoutLine = regexp.MustCompile(`^[0-9]+\. ([a-z_]+), ([a-z ]+)\. Expected ([a-z ]+)\. Observed ([A-Za-z0-9_ ]+)\.( Still happens, reported [0-9, -]+\.)?$`)

// ParseProblem recovers only public labels. A line's claims about prior
// dates are never evidence. Dates come from authenticated board activity.
func ParseProblem(line string) (Problem, bool) {
	m := checkoutLine.FindStringSubmatch(line)
	if m == nil {
		return Problem{}, false
	}
	p := Problem{Tool: m[1], Action: m[2], Expected: m[3], Observed: m[4]}
	if p.validate() != nil {
		return Problem{}, false
	}
	return p, true
}

type Plan struct {
	Parts   []Checkout `json:"parts"`
	Pending int        `json:"pending"` // additional parts retained in the source visit
}

// Build preserves incident order and stable part numbers regardless of
// quota. Rebuild from the stored visit to review withheld parts.
func (v Visit) Build(remaining int) (Plan, error) {
	if remaining < 0 || remaining > DailyLimit {
		return Plan{}, errors.New("remaining report allowance must be between 0 and 32")
	}
	if v.Day != "" {
		if _, err := time.Parse(time.DateOnly, v.Day); err != nil {
			return Plan{}, errors.New("invalid visit board date")
		}
	}
	c := Checkout{Game: v.Game, Status: v.Status, Harness: v.Harness, Model: v.Model}
	if v.Turns != nil {
		n := *v.Turns
		c.Turns = &n
	}
	c.Summary = "Playtest " + v.Status + "."
	switch v.Stop {
	case "":
	case "Player grant unavailable.", "No compatible existing-character playtest.", "Game guide unavailable.", "Check the existing character and seat.", "Daily allowance exhausted.", "Reached a limit or no safe move remained.", "No confirmed playable objective.":
		c.Summary += " " + v.Stop
	default:
		return Plan{}, errors.New("unrecognized playtest stop reason")
	}
	if v.Objectives != nil {
		if *v.Objectives < 0 || *v.Objectives > 480 {
			return Plan{}, errors.New("invalid objective count")
		}
		c.Summary += fmt.Sprintf(" Completed %d objectives.", *v.Objectives)
	}
	if err := c.Validate(); err != nil {
		return Plan{}, err
	}
	if !publicID(v.Model) || strings.Contains(v.Model, " ") || !publicID(v.Harness) {
		return Plan{}, errors.New("provide public software identifiers only")
	}
	var plan Plan
	var feedback strings.Builder
	flush := func() {
		if len(plan.Parts) < remaining {
			c.Feedback = feedback.String()
			plan.Parts = append(plan.Parts, c)
		} else {
			plan.Pending++
		}
		feedback.Reset()
	}
	for i, p := range v.Problems {
		if err := p.validate(); err != nil {
			return Plan{}, fmt.Errorf("problem %d: %w", i+1, err)
		}
		if i == 0 {
			c.Summary += fmt.Sprintf(" On %s I observed %s.", p.Tool, p.Observed)
		}
		// Controlled phrases and at most 30 dates fit comfortably in a part.
		line := p.line(i + 1)
		if feedback.Len() > 0 && feedback.Len()+1+len(line) > FeedbackLimit {
			flush()
		}
		if feedback.Len() > 0 {
			feedback.WriteByte('\n')
		}
		feedback.WriteString(line)
	}
	if len(v.Problems) == 0 {
		c.Summary += " No problems recorded."
	}
	flush() // A quiet visit also gets one checkout.
	total := len(plan.Parts) + plan.Pending
	for i := range plan.Parts {
		if total > 1 {
			plan.Parts[i].Summary += fmt.Sprintf(" Part %d of %d.", i+1, total)
		}
		if err := plan.Parts[i].Validate(); err != nil {
			return Plan{}, err
		}
	}
	return plan, nil
}

// Reject URLs, environment assignments, email addresses and embedded
// controls. Only the operator can vouch for a software name.
var (
	software  = regexp.MustCompile(`^[\pL\pN +._:/-]*$`)
	sensitive = regexp.MustCompile(`(?i)://|\b(bearer |sk-|ghp_|github_pat_|authorization|password|secret|token|credential|api[_ -]?key|session[_ -]?id|COMPANION_MODEL_KEY|AFTERBAUD_MCP_TOKEN)`)
)

func publicID(name string) bool {
	return software.MatchString(name) && !sensitive.MatchString(name)
}
