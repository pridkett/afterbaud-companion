package shift

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/journal"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/notebook"
	"afterbaud-companion/internal/policy"
	"afterbaud-companion/internal/profile"
)

type PlaytestBoard interface {
	Board
	Skill(context.Context, string) (model.Skill, error)
}

// Playtest is one authenticated visit, including orientation and all of
// today's objectives. Keep the character journal and budget across turns.
func Playtest(ctx context.Context, b PlaytestBoard, p profile.Profile, o Options, style string, router *model.Router) (Result, error) {
	board, account := b.Identity()
	if board != p.BoardID || account != p.AccountID || !slices.Contains(p.Games, o.Game) || !ValidStyle(style) || o.Create || o.Resume || o.Heal || o.Trade.Enabled || o.HoldShip != 0 || o.FoodPlanetCredits != 0 {
		return Result{}, policy.ErrDenied
	}
	if o.Duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, o.Duration)
		defer cancel()
	}
	history, err := b.CheckIn(ctx, o.Game)
	if err != nil {
		return Result{}, err
	}
	closed := console.Result{Closed: true}
	blocked := func(c console.Result, reason string, detail error) (Result, error) {
		s := session{opts: o, result: Result{ID: rand.Text(), Status: "blocked", Console: c, Recap: reason}}
		v, err := s.visit(history)
		if err == nil {
			v.Stop = reason
			err = s.checkout(ctx, b, p, v)
		}
		return s.result, errors.Join(detail, err)
	}
	r, w, err := b.RefreshGrant(ctx, o.Game)
	if err != nil || !r || !w {
		return blocked(closed, "Player grant unavailable.", policy.ErrDenied)
	}
	family := familyFor(b, o.Game)
	if family == "" || family == "exultimate" {
		return blocked(closed, "No compatible existing-character playtest.", errors.New("requires a supported existing-character game"))
	}
	d := &dailyPlay{history: history, style: style, visited: map[realmsHex]bool{}, sectors: map[int]bool{}}
	o.daily = d
	o.BuyRegion = o.BuyRegion && family == breID
	o.BoardDay = history.Day
	skill, err := b.Skill(ctx, o.Game)
	if err != nil || d.loadSkill(ctx, skill, family) != nil {
		return blocked(closed, "Game guide unavailable.", errors.New("could not load the game skill"))
	}
	if o.Character == "" || family == "sre" && o.Galaxy == "" || family == "tradewars-go" {
		c, err := discover(ctx, b, &o, family)
		d.recoveredInput = c.RecoveredInput
		if err != nil {
			return blocked(c, "Check the existing character and seat.", err)
		}
	}

	if o.Propose != nil {
		source := "built-in strategy"
		if !o.Deterministic {
			source = "model planning"
		}
		if d.guide != "" && !o.Deterministic {
			source += " with worker guide"
		}
		if len(d.saved) > 0 {
			source += " with game skill status"
		}
		if err := o.Propose("Using " + source + "."); err != nil {
			return Result{}, err
		}
	}
	return Play(ctx, b, p, o, router)
}

// Stop on a stale counter, interrupted visit, rollover, or exhausted
// allowance. Never start another turn to recover a report or failed input.
func (s *session) playDay(ctx context.Context, log *journal.Journal, family string) console.Result {
	d := s.opts.daily
	var total console.Result
	limit := s.opts.Turns
	for i := 0; i < limit; i++ {
		// Console adapters add menu steps to this allowance. Bound one
		// encounter to fit the 512-step console guard, never the whole day.
		s.opts.Turns = min(480, s.run.TurnsLeft())
		if i > 0 {
			day, err := s.board.BoardDay(ctx, s.opts.Game)
			if err != nil || day != s.opts.BoardDay || ctx.Err() != nil {
				s.result.Status = "paused"
				s.result.Recap += " Board day changed or unavailable."
				break
			}
			if !s.opts.Deterministic && (s.router.Remaining(model.Planning) == 0 || s.result.Calls >= s.opts.Calls || s.opts.CallMicros > 0 && int64(s.result.Calls) >= s.opts.SpendMicros/s.opts.CallMicros) {
				s.result.Status = "paused"
				d.cleanPause = true
				s.result.Recap += " Planning limit reached."
				break
			}
		}
		s.result.Status = "blocked"
		s.result.Recap = ""
		s.health, s.resources = nil, nil
		c := s.play(ctx, log, family)
		c.RecoveredInput = c.RecoveredInput || total.RecoveredInput || d.recoveredInput
		previous := total.Turns
		c.Steps += total.Steps
		c.Problems = append(total.Problems, c.Problems...)
		total = c
		if c.Pending || !c.Closed || c.Reason != console.Completed || s.result.Status != "finished" {
			break
		}
		if !d.stop && previous != nil && c.Turns != nil && *c.Turns >= *previous {
			s.result.Status = "paused"
			d.cleanPause = true
			s.result.Recap += " No further progress."
			total.Problems = append(total.Problems, stalledCounter)
			break
		}
		if !d.stop {
			d.completed++
		}
		if err := s.book.Record(notebook.Update{Recap: s.result.Recap}); err != nil {
			s.result.Status = "paused"
			s.result.Recap += " Notebook unavailable."
			break
		}
		if c.Turns == nil || *c.Turns == 0 || s.health != nil && *s.health <= s.opts.RetreatHP || s.run.TurnsLeft() == 0 || d.stop {
			break
		}
		if family != "lord" && family != "usurper" && family != breID && family != "the-realms" && family != "tradewars-go" && family != "sre" {
			break
		}
	}
	if total.Turns != nil && *total.Turns > 0 && s.result.Status == "finished" {
		s.result.Status = "paused"
		d.cleanPause = true
	}
	s.result.Recap = fmt.Sprintf("%d completed objectives. %s", d.completed, s.result.Recap)
	return total
}
