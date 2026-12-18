package feedback

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

var titles = map[string]string{
	"bre-native": "Barren Realms Elite", "sre": "Solar Realms Elite",
	"lord-native": "Legend of the Red Dragon", "usurper-go": "Usurper",
	"tradewars-go": "Trade Wars 2002", "the-realms": "The Realms",
	"thepit": "The PIT!", "thepit-go": "The PIT!", "exultimate": "Exultimate",
	"kitty-planets": "Kitty Planets",
}

var fixed = regexp.MustCompile(`\b(fixed|resolved|repaired)\b`)
var uncertain = regexp.MustCompile(`\b(not|never|isn't|wasn't|unconfirmed)\b|\?`)

func (i *issue) regression(id string, ref reference, notices []Announcement) bool {
	if i.private != "" {
		return false
	}
	game := regexp.MustCompile(`\b` + regexp.QuoteMeta(id) + `\b`)
	for _, a := range notices {
		if !ref.at.Before(a.At) || !i.latest.After(a.At) {
			continue
		}
		msg := strings.ToLower(a.Message)
		named := game.MatchString(msg) || (titles[id] != "" && strings.Contains(msg, strings.ToLower(titles[id])))
		if named && fixed.MatchString(msg) && !uncertain.MatchString(msg) && strings.Contains(msg, strings.ToLower(i.observed)) {
			return true
		}
	}
	return false
}

func render(b Batch, d Day, h *history) string {
	games, count := summarize(d)
	stamp, _ := date(d.Day)
	var out strings.Builder
	fmt.Fprintf(&out, "<!-- feedback-meta: day=%s pulled_at=%s complete=%t reports=%d -->\n", d.Day, b.PulledAt.UTC().Format(time.RFC3339), d.Day < b.Today, count)
	fmt.Fprintf(&out, "# Renegade BBS Feedback for %s\n\n", stamp.Format("Monday, January 2, 2006"))
	if len(games) == 0 {
		out.WriteString("No activity was recorded for this day and no work is needed.\n")
	} else {
		if d.Day == b.Today {
			out.WriteString("This day is partial. More reports may follow and existing item numbers will stay the same.\n\n")
		}
		out.WriteString("Review these player observations by game. Reproduce each issue before making changes and cover confirmed fixes with regression tests. A missing report does not establish recovery. Keep publication and announcements separate.\n")
	}
	for _, id := range slices.Sorted(maps.Keys(games)) {
		g := games[id]
		title := "Unlisted game " + fingerprint(id)[:12]
		if titles[id] != "" {
			title = titles[id] + " (" + id + ")"
		}
		fmt.Fprintf(&out, "\n## %s\n\nDistinct players %d. Finished reports %d of %d.\n", title, len(g.players), g.finished, g.reports)
		if g.withheld > 0 {
			fmt.Fprintf(&out, "Withheld possible instructions or sensitive details in %d reports.\n", g.withheld)
		}
		if len(g.issues) == 0 {
			out.WriteString("No specific failure recorded.\n")
		} else {
			out.WriteString("\n### Issues to fix\n")
		}
		items := slices.Collect(maps.Values(g.issues))
		slices.SortFunc(items, func(a, b *issue) int {
			return cmp.Or(cmp.Compare(a.impact(), b.impact()), cmp.Compare(len(b.players), len(a.players)), cmp.Compare(a.key, b.key))
		})
		for _, i := range items {
			ref := h.remember(d.Day, i)
			fmt.Fprintf(&out, "\n#### Issue %d. %s (%d of %d players)\n\n", ref.number, i.observed, len(i.players), len(g.players))
			if i.private != "" {
				fmt.Fprintf(&out, "The text did not match a public label. Check report %d for this game in the private snapshot. Triage is complete when a SysOp can reproduce the observation and describe the expected behavior.\n", i.reportIndex)
			} else {
				if i.tool != "" {
					fmt.Fprintf(&out, "Tool `%s`, action %s. ", i.tool, i.action)
				}
				fmt.Fprintf(&out, "Expected %s. Observed `%s`.\n", i.expected, i.observed)
				fmt.Fprintf(&out, "- Done when a repeat test confirms %s without the reported failure.\n", i.expected)
			}
			if ref.day < d.Day {
				fmt.Fprintf(&out, "- Also reported on %s. Check whether an earlier fix was deployed and held.\n", ref.day)
			}
			if i.regression(id, ref, b.Announcements) {
				out.WriteString("- Possible regression. Reports occurred before and after a matching fix announcement.\n")
			}
		}
		if len(g.balance) > 0 {
			out.WriteString("\n### Difficulty and balance\n\n")
			for _, label := range slices.Sorted(maps.Keys(g.balance)) {
				fmt.Fprintf(&out, "- %d of %d reports mention %s.\n", g.balance[label], g.reports, label)
			}
		}
	}
	h.markers(&out, d.Day)
	return out.String()
}
