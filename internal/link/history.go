package link

import (
	"context"
	"errors"
	"strings"
	"time"

	"afterbaud-companion/internal/report"
)

// History contains only the authenticated player's public problem labels.
// Never expose text, aliases or other players' data to the adapter or model.
type History struct {
	Day    string
	Issues []Issue
}

type Issue struct {
	report.Problem
	ReportDay   string
	Latest, Fix time.Time
}

type notice struct {
	At      time.Time
	Message string
}

// CheckIn replaces the visit's board-date lookup. The board enforces
// ownership by authenticated account, not by the mutable display alias.
func (b *Board) CheckIn(ctx context.Context, game string) (History, error) {
	const tool = "afterbaud_get_agent_activity"
	if b.boardID == "" || b.accountID == "" || !b.hasRight(game, "read") || !b.HasTool(tool) {
		return History{}, errDeclined
	}
	var today struct {
		activityDay
		Announcements []notice
	}
	schema := fields{"game": "string", "feedback_only": "boolean", "start_day": "string", "end_day": "string"}
	ranges := schema.accepts(b.schemas[tool])
	args := map[string]any{"game": game}
	if ranges {
		args["feedback_only"] = true
	}
	if err := b.call(ctx, tool, args, &today); err != nil {
		return History{}, err
	}
	date, err := time.Parse(time.DateOnly, today.Day)
	if err != nil || len(today.Announcements) > 100 {
		return History{}, errors.New("invalid player check-in")
	}
	var past struct{ Days []activityDay }
	if ranges {
		args["start_day"] = date.AddDate(0, 0, -29).Format(time.DateOnly)
		args["end_day"] = date.AddDate(0, 0, -1).Format(time.DateOnly)
		if err := b.call(ctx, tool, args, &past); err != nil {
			return History{}, err
		}
		if len(past.Days) != 29 {
			return History{}, errors.New("incomplete player history")
		}
	}
	return history(game, date, append(past.Days, today.activityDay), today.Announcements)
}

func history(game string, date time.Time, days []activityDay, notices []notice) (History, error) {
	h := History{Day: date.Format(time.DateOnly)}
	var player string
	index := map[[4]string]int{}
	for i, day := range days {
		want := date.AddDate(0, 0, i+1-len(days))
		a, err := day.validate(game, want.Format(time.DateOnly))
		if err != nil {
			return History{}, err
		}
		if len(a.Reports) == 0 {
			continue
		}
		alias := day.Games[0].Player
		if strings.TrimSpace(alias) == "" || player != "" && player != alias {
			return History{}, errors.New("ambiguous player history")
		}
		player = alias
		for _, r := range a.Reports {
			// The board date is authoritative. Stored timestamps may be
			// normalized to UTC, so allow any civil offset from UTC-12 to UTC+14.
			if r.At.Before(want.Add(-14*time.Hour)) || !r.At.Before(want.Add(36*time.Hour)) {
				return History{}, errors.New("report timestamp outside board date")
			}
			for line := range strings.SplitSeq(r.Feedback, "\n") {
				p, ok := report.ParseProblem(strings.TrimSpace(line))
				if !ok {
					continue
				}
				key := [4]string{p.Tool, p.Action, p.Expected, p.Observed}
				j, ok := index[key]
				if !ok {
					j = len(h.Issues)
					index[key] = j
					h.Issues = append(h.Issues, Issue{Problem: p})
				}
				item := &h.Issues[j]
				if r.At.After(item.Latest) {
					item.Latest, item.ReportDay = r.At, day.Day
				}
				dates := item.Previous
				if day.Day < h.Day && (len(dates) == 0 || dates[len(dates)-1] != day.Day) {
					item.Previous = append(dates, day.Day)
				}
			}
		}
	}
	// Match only a complete first sentence. A later failure supersedes
	// an announcement. A notice by itself never confirms recovery.
	now := time.Now()
	for _, n := range notices {
		if n.At.IsZero() || n.At.After(now) || !n.At.Before(date.Add(36*time.Hour)) || len(n.Message) > 500 {
			continue
		}
		line, _, _ := strings.Cut(n.Message, ".")
		verb, subject, _ := strings.Cut(strings.ToLower(line), " ")
		if verb != "fixed" && verb != "resolved" && verb != "repaired" {
			continue
		}
		for i := range h.Issues {
			item := &h.Issues[i]
			if n.At.After(item.Latest) && n.At.After(item.Fix) && subject == game+" "+item.Tool+" "+strings.ToLower(item.Observed) {
				item.Fix = n.At
			}
		}
	}
	return h, nil
}
