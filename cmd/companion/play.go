package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/shift"
)

func init() {
	register("play", "Play one game objective within turn and time limits", playCommand)
}

func playOptions(o *shift.Options) *options {
	flags := flag.NewFlagSet("play", flag.ContinueOnError)
	opts := &options{FlagSet: flags}
	flags.StringVar(&opts.profile, "profile", "default", "Saved player profile `name`.")
	flags.StringVar(&opts.models, "models", "", "Planning profiles JSON `file`. Overrides COMPANION_MODELS.")
	flags.StringVar(&o.Game, "game", "", "enabled installation ID")
	flags.StringVar(&o.Character, "character", "", "exact in-game name (board alias for a new PIT! fighter)")
	flags.StringVar(&o.Galaxy, "galaxy", "", "exact SRE galaxy name")
	flags.IntVar(&o.FoodPlanetCredits, "food-planet-credits", 0, "allow one SRE food planet in saved phase 11 up to this many credits")
	flags.BoolVar(&o.Create, "create", false, "allow entry that registers a character")
	flags.BoolVar(&o.Resume, "resume", false, "continue a saved PIT! trainee fight or finish BRE spending without buying")
	flags.BoolVar(&o.BuyRegion, "buy-region", false, "allow one agricultural region in native BRE for up to 5000 gold, keeping 1000 in reserve")
	flags.BoolVar(&o.Heal, "heal", false, "allow paying for full healing in The PIT!")
	flags.BoolVar(&o.File, "file", false, "submit and verify this visit's checkout after closing")
	flags.BoolVar(&o.Deterministic, "deterministic", false, "use the adapter's first legal choice without a model")
	flags.Int64Var(&o.CallMicros, "call-micros", -1, "Set the maximum price per request in millionths. Required for model planning. Use 0 only for free inference.")
	flags.Int64Var(&o.SpendMicros, "spend-micros", 0, "Total model budget in millionths. Defaults to zero.")
	flags.IntVar(&o.Calls, "calls", 32, "maximum planning requests")
	flags.IntVar(&o.Turns, "turns", 64, "maximum game turns or combat choices including retreat")
	flags.IntVar(&o.RetreatHP, "retreat-hp", 5, "attempt retreat at or below this HP (a loss in The PIT!)")
	flags.DurationVar(&o.Duration, "duration", 3*time.Minute, "time limit for this job")
	return opts
}

func playCommand(ctx context.Context, args []string) error {
	var o shift.Options
	flags := playOptions(&o)
	if err := parseFlags(flags.FlagSet, args); err != nil {
		return err
	}
	if o.Deterministic && flags.models != "" {
		return errors.New("choose either -models or -deterministic")
	}
	if err := o.Validate(); err != nil {
		return err
	}
	p, err := profile.Load(flags.profile)
	if err != nil {
		return err
	}
	var router *model.Router
	if !o.Deterministic {
		router, err = model.Load(flags.models)
		if err != nil {
			return err
		}
		if _, err = router.Describe(model.Planning); err != nil {
			return err
		}
	}
	b, err := link.ConnectProfile(ctx, p)
	if err != nil {
		return err
	}
	defer b.Close()
	if router != nil {
		router = router.WithBoardKey(b.UsesKey)
	}
	o.Started = func(id string) { fmt.Fprintln(os.Stderr, "Visit", id) }
	r, err := shift.Play(ctx, b, p, o, router)
	if r.ID != "" {
		fmt.Println(r)
	}
	return err
}
