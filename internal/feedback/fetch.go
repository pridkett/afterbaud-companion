package feedback

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/report"
)

type response struct {
	Day
	Days          []Day          `json:"days"`
	Announcements []Announcement `json:"announcements"`
}

func (d Day) valid() bool {
	if _, err := date(d.Day); err != nil || d.Games == nil {
		return false
	}
	for _, g := range d.Games {
		if strings.TrimSpace(g.Player) == "" || strings.TrimSpace(g.Game) == "" || strings.HasPrefix(g.Game, "@") || len(g.Reports) > report.DailyLimit {
			return false
		}
		for _, r := range g.Reports {
			c := report.Checkout{Game: g.Game, Status: r.Status, Summary: r.Summary, Turns: r.Turns, Harness: r.Harness, Model: r.Model, Feedback: r.Feedback}
			if r.At.IsZero() || c.Validate() != nil {
				return false
			}
		}
	}
	return true
}

// Fetch uses a dedicated process environment. Never open or update local
// storage until the board has confirmed an exclusive admin-read grant.
func Fetch(ctx context.Context, root, named string) (Batch, error) {
	if !filepath.IsAbs(root) {
		return Batch{}, errors.New("supply an absolute SysOp -root directory")
	}
	if named != "" {
		if _, err := date(named); err != nil {
			return Batch{}, err
		}
	}
	s, err := link.NewSysOp(os.Getenv("AFTERBAUD_SYSOP_URL"), os.Getenv("AFTERBAUD_SYSOP_TOKEN"))
	if err != nil {
		return Batch{}, err
	}
	raw, err := s.Activity(ctx, "", "")
	if err != nil {
		return Batch{}, err
	}
	var probe response
	if json.Unmarshal(raw, &probe) != nil || !probe.Day.valid() {
		return Batch{}, errors.New("invalid board day response")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return Batch{}, err
	}
	previous, err := Load(root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Batch{}, err
	}
	if previous.BoardID != "" && previous.BoardID != s.BoardID() {
		return Batch{}, errors.New("choose a separate SysOp directory per board")
	}
	b, pull, err := plan(root, probe.Day.Day, named)
	if err != nil {
		return Batch{}, err
	}
	b.BoardID, b.Announcements = s.BoardID(), probe.Announcements
	if len(pull) > 0 {
		if err := b.collect(ctx, s, pull); err != nil {
			return Batch{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return Batch{}, err
	}
	b.PulledAt = time.Now().UTC()
	if err := save(root, b); err != nil {
		return Batch{}, err
	}
	if len(b.Failed) > 0 {
		return b, errors.New("activity unavailable for one or more days. Retry before finalizing those days")
	}
	return b, nil
}

// One inclusive range may contain already completed days. Keep only exact,
// unique matches. Fall back serially for absent, duplicate or invalid dates.
func (b *Batch) collect(ctx context.Context, s *link.SysOp, pull []string) error {
	raw, err := s.Activity(ctx, pull[0], pull[len(pull)-1])
	if errors.Is(err, link.ErrSysOpGrant) {
		return err
	}
	days := map[string]Day{}
	var result response
	if err == nil && json.Unmarshal(raw, &result) == nil {
		b.Announcements = result.Announcements
		for _, d := range result.Days {
			if _, exists := days[d.Day]; exists {
				days[d.Day] = Day{}
			} else {
				days[d.Day] = d
			}
		}
	}
	for _, day := range pull {
		if err := ctx.Err(); err != nil {
			return err
		}
		d := days[day]
		if !d.valid() {
			raw, err := s.Activity(ctx, day, "")
			if errors.Is(err, link.ErrSysOpGrant) {
				return err
			}
			var one response
			if err != nil || json.Unmarshal(raw, &one) != nil || one.Day.Day != day || !one.Day.valid() {
				b.Failed = append(b.Failed, day)
				continue
			}
			d = one.Day
			b.Announcements = one.Announcements
		}
		b.Days = append(b.Days, d)
	}
	return nil
}
