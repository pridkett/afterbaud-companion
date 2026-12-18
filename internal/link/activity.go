package link

import (
	"context"
	"errors"
	"time"

	"afterbaud-companion/internal/report"
)

type Report struct {
	report.Checkout
	At time.Time `json:"reported_at"`
}

// Activity is scoped to one player and installation. Ignore announcements,
// aliases, current status and other fields unrelated to the receipt.
type Activity struct {
	Day     string
	Played  bool
	Reports []Report
}

func (b *Board) BoardDay(ctx context.Context, game string) (string, error) {
	a, err := b.Activity(ctx, game, "")
	return a.Day, err
}

type activityDay struct {
	Day   string
	Games []struct {
		Game, Player string
		Played       time.Time `json:"last_played"`
		Reports      []Report
	}
}

// Activity uses the board clock when day is empty.
func (b *Board) Activity(ctx context.Context, game, day string) (Activity, error) {
	if !b.Enabled(game) || !b.HasTool("afterbaud_get_agent_activity") {
		return Activity{}, errDeclined
	}
	in := map[string]string{"game": game}
	if day != "" {
		in["day"] = day
	}
	var result activityDay
	if err := b.call(ctx, "afterbaud_get_agent_activity", in, &result); err != nil {
		return Activity{}, err
	}
	return result.validate(game, day)
}

func (result activityDay) validate(game, day string) (Activity, error) {
	invalid := errors.New("invalid or ambiguous player activity")
	if _, err := time.Parse(time.DateOnly, result.Day); err != nil || (day != "" && day != result.Day) || result.Games == nil || len(result.Games) > 1 {
		return Activity{}, invalid
	}
	a := Activity{Day: result.Day}
	if len(result.Games) == 1 {
		g := result.Games[0]
		if g.Game != game || len(g.Reports) > report.DailyLimit {
			return Activity{}, invalid
		}
		for i := range g.Reports {
			r := &g.Reports[i]
			if r.Game != "" && r.Game != game {
				return Activity{}, invalid
			}
			r.Game = game
			if r.At.IsZero() || r.Validate() != nil {
				return Activity{}, invalid
			}
		}
		a.Played, a.Reports = !g.Played.IsZero(), g.Reports
	}
	return a, nil
}

func (b *Board) ReportGame(ctx context.Context, c report.Checkout) (bool, error) {
	if !b.hasRight(c.Game, "write") || !b.reportSupported() || c.Validate() != nil {
		return false, errDeclined
	}
	var receipt struct{ Saved *bool }
	if err := b.call(ctx, "afterbaud_report_game", c, &receipt); err != nil {
		return false, err
	}
	if receipt.Saved == nil {
		return false, errors.New("missing board receipt")
	}
	return *receipt.Saved, nil
}
