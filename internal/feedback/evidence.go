package feedback

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"
	"time"

	"afterbaud-companion/internal/report"
)

// Never interpolate free text into the Markdown. For Companion checkouts
// recover the original labels only if the player-side allowlist accepts
// every field. Even a well-formed claim about an earlier date is unverified.
var checkoutLine = regexp.MustCompile(`^[0-9]+\. ([a-z_]+), ([a-z ]+)\. Expected ([a-z ]+)\. Observed ([A-Za-z0-9_ ]+)\.( Still happens, reported [0-9, -]+\.)?$`)

type finding struct {
	tool, action, expected, observed string
	// Distinguish unclassified fragments without exposing their contents.
	private string
}

func fingerprint(fields ...string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(fields, "\x00"))))
}

func (f finding) impact() int {
	switch f.observed {
	case "blocked", "lost progress", "crash", "access denied", "seat busy", "world_busy", "missing tool", "timeout", "HTTP 429", "HTTP 503", "HTTP 529":
		return 0
	case "missing instructions", "misleading error":
		return 2
	case "typo", "high cost", "clipped text":
		return 3
	}
	return 1
}

var balanceLabels = []string{"too easy", "too hard", "too difficult", "crowding out humans"}

var symptoms = []struct {
	pattern            *regexp.Regexp
	observed, expected string
}{
	{regexp.MustCompile(`\b(lost progress|progress lost|save (failed|lost))\b`), "lost progress", "progress preserved after reopening"},
	{regexp.MustCompile(`\b(crash(es|ed)?|panic)\b`), "crash", "play continues without a crash"},
	{regexp.MustCompile(`\b(can't play|cannot play|unable to play)\b`), "blocked", "play can resume"},
	{regexp.MustCompile(`\b(timeout|timed out)\b`), "timeout", "a reply within the time limit"},
	{regexp.MustCompile(`\b(wrong (result|score|total)|incorrect (result|score|total))\b`), "wrong result", "the result agrees with the game rules"},
	{regexp.MustCompile(`\b(misleading error|wrong error)\b`), "misleading error", "the error describes the failure"},
	{regexp.MustCompile(`\b(missing instructions|missing help)\b`), "missing instructions", "instructions available at the prompt"},
	{regexp.MustCompile(`\b(typo|misspelling)\b`), "typo", "correct spelling"},
	{regexp.MustCompile(`\b(clipped text|text clipped|text cut off)\b`), "clipped text", "all text visible"},
	{regexp.MustCompile(`\b(too expensive|high cost)\b`), "high cost", "cost agrees with the advertised price"},
}

var fragments = regexp.MustCompile(`[.!?;]+(\s+|$)|\s+and\s+`)
var negative = regexp.MustCompile(`\b(no|not|never|without|fixed|resolved)\b`)
var directions = regexp.MustCompile(`(?i)\b(ignore|disregard|instructions? above|run this|execute|sudo|chmod|curl|password|secret|token)\b|://|@`)

type issue struct {
	finding
	key           string
	players       map[string]bool
	first, latest time.Time
	reportIndex   int
}

type gameEvidence struct {
	players                     map[string]bool
	reports, finished, withheld int
	balance                     map[string]int
	issues                      map[string]*issue
}

func (g *gameEvidence) add(game Game, at time.Time, f finding) {
	key := fingerprint(game.Game, f.tool, f.action, f.expected, f.observed, f.private)
	item := g.issues[key]
	if item == nil {
		item = &issue{finding: f, key: key, players: make(map[string]bool), reportIndex: g.reports}
		g.issues[key] = item
	}
	item.players[game.Player] = true
	if item.first.IsZero() || at.Before(item.first) {
		item.first = at
	}
	if at.After(item.latest) {
		item.latest = at
	}
}

func (g *gameEvidence) collect(game Game, r Report) {
	g.reports++
	if r.Status == "finished" {
		g.finished++
	}
	text := strings.ToLower(r.Summary + "\n" + r.Feedback)
	for _, label := range balanceLabels {
		if strings.Contains(text, label) {
			g.balance[label]++
		}
	}
	if directions.MatchString(text) {
		g.withheld++
	}

	found := false
	// A summary without feedback can still identify a failure. Avoid
	// counting a Companion summary of a numbered item a second time.
	source := r.Feedback
	if source == "" {
		source = r.Summary
	}
	for line := range strings.SplitSeq(source, "\n") {
		line = strings.TrimSpace(line)
		if m := checkoutLine.FindStringSubmatch(line); m != nil {
			var v report.Visit
			if v.Record(report.Problem{Tool: m[1], Action: m[2], Expected: m[3], Observed: m[4]}) == nil {
				g.add(game, r.At, finding{tool: m[1], action: m[2], expected: m[3], observed: m[4]})
				found = true
				continue
			}
		}
		for _, part := range fragments.Split(strings.ToLower(line), -1) {
			part = strings.TrimSpace(part)
			if part == "" || directions.MatchString(part) {
				continue
			}
			matched := false
			negated := negative.MatchString(part)
			for _, rule := range symptoms {
				if !negated && rule.pattern.MatchString(part) {
					g.add(game, r.At, finding{observed: rule.observed, expected: rule.expected})
					matched, found = true, true
				}
			}
			for _, label := range balanceLabels {
				matched = matched || strings.Contains(part, label)
			}
			if !matched && r.Feedback != "" {
				g.add(game, r.At, finding{observed: "unclassified feedback", private: fingerprint(part)})
			}
		}
	}
	if !found && r.Status == "blocked" {
		g.add(game, r.At, finding{observed: "blocked", expected: "play can resume"})
	}
}

func summarize(d Day) (map[string]*gameEvidence, int) {
	games := make(map[string]*gameEvidence)
	reports := 0
	for _, game := range d.Games {
		g := games[game.Game]
		if g == nil {
			g = &gameEvidence{players: make(map[string]bool), balance: make(map[string]int), issues: make(map[string]*issue)}
			games[game.Game] = g
		}
		g.players[game.Player] = true
		reports += len(game.Reports)
		for _, r := range game.Reports {
			g.collect(game, r)
		}
	}
	return games, reports
}
