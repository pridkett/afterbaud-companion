package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"afterbaud-companion/internal/ledger"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/night"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/shift"
)

func init() { register("night", "Schedule or run a local Night Shift", nightCommand) }

func loadNight(ctx context.Context, flags *options) (night.Plan, error) {
	p := night.Plan{ProfileName: flags.profile}
	f, err := os.Open(flags.plan)
	if err != nil {
		return p, errors.New("provide a readable -plan JSON file")
	}
	defer f.Close()
	const limit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	var rows [][]string
	if err != nil || len(data) > limit || json.Unmarshal(data, &rows) != nil || len(rows) == 0 {
		return p, errors.New("use a nonempty JSON list of play argument lists up to 64 KiB")
	}
	seen := map[string]bool{}
	for i, args := range rows {
		var o shift.Options
		job := playOptions(&o)
		if err := parseFlags(job.FlagSet, args); err != nil {
			return p, fmt.Errorf("invalid play arguments in job %d", i+1)
		}
		nested := false
		job.Visit(func(f *flag.Flag) {
			if f.Name == "profile" || f.Name == "models" || f.Name == "headless" || f.Name == "all" || f.Name == "style" || f.Name == "share-persona" {
				nested = true
			}
		})
		if nested {
			return p, errors.New("use single-objective jobs and set -profile, -models and -headless on night only")
		}
		if job.game == "" {
			if flags.profile == "" {
				return p, fmt.Errorf("job %d: specify --game to preview without a saved profile", i+1)
			}
			job.profile, job.headless = flags.profile, flags.headless
			if _, err := job.loadPlayer(ctx); err != nil {
				return p, fmt.Errorf("job %d: %w", i+1, err)
			}
			// Bind the daily plan digest to the resolved installation.
			rows[i] = append([]string{"-game", job.game}, args...)
		}
		o.Game = job.game
		if seen[o.Game] {
			return p, errors.New("use one job per game")
		}
		if err := o.Validate(); err != nil {
			return p, fmt.Errorf("job %d: %w", i+1, err)
		}
		if o.Game == "exultimate" && !o.Create {
			return p, errors.New("headless Exultimate requires -create on a dedicated account")
		}
		seen[o.Game] = true
		p.Jobs = append(p.Jobs, o)
		if !o.Deterministic && p.Planner == nil {
			p.Planner, err = model.Load(flags.models)
			if err != nil {
				return p, err
			}
		}
	}
	route := ""
	if p.Planner != nil {
		route, err = p.Planner.Describe(model.Planning)
		if err != nil {
			return p, err
		}
	} else if flags.models != "" {
		return p, errors.New("remove -models for deterministic jobs")
	}
	canonical, _ := json.Marshal(rows)
	p.Digest = ledger.Digest(append(canonical, route...))
	return p, nil
}

var goals = map[string]string{
	"exultimate":    "inspect the opening or approach one visible Talk target",
	"thepit":        "fight a trainee and deposit pocket gold",
	"thepit-go":     "fight a trainee and deposit pocket gold",
	"lord":          "search the forest once",
	"lord-native":   "search the forest once",
	"usurper":       "one solo dungeon encounter",
	"usurper-go":    "one solo dungeon encounter",
	"kitty-planets": "survey an existing captain without changing orders",
	"the-realms":    "explore one safe adjacent hex",
	"bre-native":    "one economic year",
	"sre":           "inspect the dashboard or buy one food planet in saved phase 11",
	"tradewars-go":  "transit, scan, dock and trade",
}

func previewNight(w io.Writer, p night.Plan) {
	if p.Planner != nil {
		desc, _ := p.Planner.Describe(model.Planning)
		fmt.Fprintln(w, desc)
	}
	for _, o := range p.Jobs {
		goal := goals[o.Game]
		if o.HoldShip > 0 {
			goal = fmt.Sprintf("draft one free hold for ship %d in an empty draft, without submitting", o.HoldShip)
		}
		if o.Resume && o.Game == "bre-native" {
			goal = "finish saved spending without purchases"
		}
		fmt.Fprintf(w, "%s %q · %s\n  Up to %d turns · %s", o.Game, o.Character, goal, o.Turns, o.Duration)
		switch o.Game {
		case "thepit", "thepit-go", "lord", "lord-native", "usurper", "usurper-go":
			fmt.Fprintf(w, " · retreat HP %d", o.RetreatHP)
		}
		fmt.Fprintln(w)
		if o.Deterministic {
			fmt.Fprintln(w, "  No inference")
		} else {
			fmt.Fprintf(w, "  Up to %d model calls · %d micros/call · %d micros total\n", o.Calls, o.CallMicros, o.SpendMicros)
		}
		fmt.Fprintf(w, "  Register %t · continue saved game %t · paid healing %t · file report %t\n", o.Create, o.Resume, o.Heal, o.File)
		if o.BuyRegion {
			fmt.Fprintln(w, "  One agricultural region up to 5000 gold, reserve 1000")
		}
		if o.Galaxy != "" {
			fmt.Fprintf(w, "  Galaxy %q · food planet cap %d credits\n", o.Galaxy, o.FoodPlanetCredits)
		}
		if t := o.Trade; t.Enabled {
			fmt.Fprintf(w, "  Ship %q · buy at %d · sell at %d (0 disables sale) · commodity %d x %d\n  Buy up to %d/unit · sell from %d/unit · keep %d cash and %d fuel\n", t.Ship, t.To, t.SellAt, t.Commodity, t.Quantity, t.MaxPrice, t.MinPrice, t.Cash, t.Fuel)
		}
	}
}

func recapNight(w io.Writer, p profile.Profile) error {
	s, err := night.Read(p)
	if err != nil {
		return err
	}
	if s.ID == "" {
		fmt.Fprintln(w, "No Night Shift visits yet.")
	} else {
		fmt.Fprintf(w, "Run %s · board day %s\n", s.ID, s.Day)
	}
	if s.Pause != "" {
		fmt.Fprintln(w, "Paused ·", s.Pause)
	}
	for _, j := range s.Jobs {
		turns := "unknown"
		if j.Turns != nil {
			turns = fmt.Sprint(*j.Turns)
		}
		fmt.Fprintf(w, "%s · %s", j.Game, j.State)
		if j.Recap != "" {
			fmt.Fprint(w, " · ", j.Recap)
		}
		if j.State == "busy" {
			fmt.Fprint(w, " · retry after ", j.RetryAt.Format(time.RFC3339))
		}
		fmt.Fprintln(w)
		if j.Visit != "" {
			fmt.Fprintf(w, "  Visit %s · %s · turns left %s · %d model calls", j.Visit, j.Report, turns, j.Calls)
			if j.Reserved > 0 {
				fmt.Fprintf(w, " (up to %d reserved)", j.Reserved)
			}
			fmt.Fprintln(w)
		}
	}
	return nil
}

func nightCommand(ctx context.Context, args []string) error {
	if len(args) == 0 || !slices.Contains(children["night"], args[0]) {
		return errors.New("choose a night action")
	}
	action := args[0]
	flags := optionsFor("night " + action)
	if err := flags.parse(ctx, args[1:]); err != nil {
		return err
	}
	out := output(ctx)
	if action == "preview" || action == "once" || action == "watch" {
		plan, err := loadNight(ctx, flags)
		if err != nil {
			return err
		}
		previewNight(out, plan)
		if action == "preview" {
			return nil
		}
		plan.Player, err = profile.Load(flags.profile)
		if err != nil {
			return err
		}
		for _, job := range plan.Jobs {
			if !slices.Contains(plan.Player.Games, job.Game) {
				return errors.New("plan includes a game outside this profile")
			}
		}
		if action == "once" {
			return errors.Join(plan.Run(ctx, ""), recapNight(out, plan.Player))
		}
		schedule, err := night.Daily(flags.zone, flags.at)
		if err != nil {
			return err
		}
		fmt.Fprintln(out, "Watching daily at", flags.at, flags.zone, "· Ctrl+C stops the watcher")
		for {
			s, err := night.Read(plan.Player)
			if err != nil {
				return err
			}
			if s.Pause != "" {
				return night.ErrPaused
			}
			if date := schedule.Due(time.Now(), s.Scheduled); date != "" {
				if err := errors.Join(plan.Run(ctx, date), recapNight(out, plan.Player)); err != nil {
					return err
				}
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(15 * time.Second):
			}
		}
	}
	p, err := profile.Load(flags.profile)
	if err != nil {
		return err
	}
	if action == "skip" && flags.game == "" {
		state, err := night.Read(p)
		if err != nil {
			return err
		}
		flags.game, err = flags.choose(ctx, "game", state.PendingGames())
		if err != nil {
			return err
		}
	}
	if action != "status" {
		if err := night.Control(p, action, flags.game); err != nil {
			return err
		}
	}
	return recapNight(out, p)
}
