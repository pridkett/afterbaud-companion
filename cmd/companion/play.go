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
	register("play", "companion play -game thepit -character NAME [-profile NAME] [-models FILE -call-micros N | -deterministic]  Run one bounded shift", playCommand)
}

func playCommand(ctx context.Context, args []string) error {
	var o shift.Options
	flags := flag.NewFlagSet("play", flag.ContinueOnError)
	name := flags.String("profile", "default", "saved player profile")
	path := flags.String("models", "", "model profiles JSON with planning route (defaults to COMPANION_MODELS)")
	flags.StringVar(&o.Game, "game", "", "enabled installation ID")
	flags.StringVar(&o.Character, "character", "", "exact in-game name (board alias for a new fighter)")
	flags.BoolVar(&o.Create, "create", false, "allow entry that registers a character")
	flags.BoolVar(&o.Resume, "resume", false, "continue a saved single trainee fight on a fresh seat")
	flags.BoolVar(&o.Heal, "heal", false, "allow paying for a full heal from pocket gold")
	flags.BoolVar(&o.File, "file", false, "submit and verify this visit's checkout after closing")
	flags.BoolVar(&o.Deterministic, "deterministic", false, "use the adapter's first legal choice without a model")
	flags.Int64Var(&o.CallMicros, "call-micros", -1, "required maximum price per model request in millionths (0 for free)")
	flags.Int64Var(&o.SpendMicros, "spend-micros", 0, "total model budget in millionths")
	flags.IntVar(&o.Calls, "calls", 32, "maximum planning requests")
	flags.IntVar(&o.Turns, "turns", 64, "maximum combat choices, including retreat")
	flags.IntVar(&o.RetreatHP, "retreat-hp", 5, "retreat at or below this HP (counts as one loss)")
	flags.DurationVar(&o.Duration, "duration", 3*time.Minute, "time limit for this job")
	if err := parseFlags(flags, args); err != nil {
		return err
	}
	if o.Deterministic && *path != "" {
		return errors.New("choose either -models or -deterministic")
	}
	if err := o.Validate(); err != nil {
		return err
	}
	p, err := profile.Load(*name)
	if err != nil {
		return err
	}
	var router *model.Router
	if !o.Deterministic {
		router, err = model.Load(*path)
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
