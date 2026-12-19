package cli

import (
	"context"
	"errors"
	"time"

	"afterbaud-companion/internal/deck"
	"afterbaud-companion/internal/night"
	"afterbaud-companion/internal/outbox"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/service"
)

func init() {
	register("dashboard", "Attach to a player service and inspect local visits", dashboardCommand)
}

func dashboardCommand(ctx context.Context, args []string) error {
	flags := optionsFor("dashboard")
	if err := flags.parse(ctx, args); err != nil {
		return err
	}
	p, err := profile.Load(flags.profile)
	if err != nil {
		return errors.New("load a saved player profile or pair one with companion init")
	}
	_, err = deck.Dashboard(ctx, flags.profile, flags.kitty, flags.contrast || !output(ctx).color, func(ctx context.Context) deck.Player {
		return dashboardView(ctx, flags.profile, p, flags.id)
	})
	return err
}

func inspectHelper(ctx context.Context, name string) service.Snapshot {
	read, cancel := context.WithTimeout(ctx, 600*time.Millisecond)
	defer cancel()
	helper, err := service.Inspect(read, name)
	if err != nil {
		return service.Snapshot{State: "unreachable"}
	}
	return helper
}

func dashboardView(ctx context.Context, name string, p profile.Profile, pinned string) deck.Player {
	helper := inspectHelper(ctx, name)
	status, err := night.Snapshot(p)
	view := project(p, status, pinned)
	view.Helper = helper
	view.Unreadable = err != nil
	return view
}

func project(p profile.Profile, status night.Status, pinned string) deck.Player {
	view := deck.Player{Day: status.Day, Paused: status.Pause != ""}
	add := func(game, id string) {
		st, err := outbox.Snapshot(p, id)
		state := "verified"
		switch {
		case err != nil:
			state = "unavailable"
		case st.Reason == "approval required":
			state = "needs approval"
		case st.Retained():
			state = "retained"
		case st.Reason != "":
			state = "review outbox"
		case st.Filed < st.Total:
			state = "ready to file"
		}
		view.Reports = append(view.Reports, deck.Receipt{Game: game, State: state, Filed: st.Filed, Pending: st.Total - st.Filed})
	}
	for _, j := range status.Jobs {
		goal := goals[j.Game]
		switch j.Game {
		case "thepit", "thepit-go":
			goal = "fight trainee, bank gold"
		case "kitty-planets":
			goal = "survey captain"
			if j.DraftHold {
				goal = "draft one hold, no submit"
			}
		case "sre":
			goal = "inspect or buy food planet"
		case "exultimate":
			goal = "inspect or approach for Talk"
		case "tradewars-go":
			goal = "transit, scan, dock, trade"
		}
		if j.Resume && j.Game == "bre-native" {
			goal = "finish saved spending"
		}
		view.Jobs = append(view.Jobs, deck.Visit{Game: j.Game, State: j.State, Goal: goal, Turns: j.Turns, Calls: j.Calls, Reserved: j.Reserved})
		if j.Visit != "" && j.State != "running" {
			add(j.Game, j.Visit)
			if pinned == j.Visit {
				pinned = ""
			}
		}
	}
	if pinned != "" {
		add("Pinned visit", pinned)
	}
	return view
}
