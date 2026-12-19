package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/journal"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/shift"
)

// Shorthands name the native installations. Never send a BRE command to
// the DOS door, or silently switch between two installations of a family.
func dailyGames(games []string, name string, all bool) ([]string, error) {
	if all {
		return slices.Clone(games), nil
	}
	aliases := map[string]string{"bre": "bre-native", "lord": "lord-native", "usurper": "usurper-go", "thepit": "thepit-go", "pit": "thepit-go", "tradewars": "tradewars-go", "realms": "the-realms"}
	id := strings.ToLower(name)
	if preferred := aliases[id]; preferred != "" && (id == "bre" || slices.Contains(games, preferred)) {
		id = preferred
	}
	if !slices.Contains(games, id) {
		return nil, errors.New("game not enabled. Use an installation ID from companion scan")
	}
	return []string{id}, nil
}

// Daily play follows the game's counter. Give the existing decreasing
// policy counters their full range unless the player sets a smaller budget.
// Keep the single-objective defaults used by Night Shift separate.
func dailyDefaults(flags *options, o *shift.Options) error {
	file, buy := true, true
	calls, turns := math.MaxInt, math.MaxInt
	var duration time.Duration
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "calls":
			calls = o.Calls
		case "turns":
			turns = o.Turns
		case "duration":
			duration = o.Duration
		case "file":
			file = o.File
		case "buy-region":
			buy = o.BuyRegion
		}
	})
	if turns < 1 || o.Duration <= 0 || o.RetreatHP < 0 || calls < 0 || o.SpendMicros < 0 {
		return errors.New("invalid playtest budget")
	}
	o.File, o.BuyRegion = file, buy
	o.Calls, o.Turns, o.Duration = calls, turns, duration
	return nil
}

// Only an entirely unconfigured model may default to local play. Never
// substitute a different strategy or provider for a broken configuration.
func dailyPlanner(flags *options, opts *shift.Options) (*model.Router, error) {
	opts.OmitPersona = !flags.sharePersona
	if opts.Deterministic {
		if flags.models != "" {
			return nil, errors.New("choose either --models or --deterministic")
		}
		return nil, nil
	}
	var priced, spend bool
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "call-micros":
			priced = true
		case "spend-micros":
			spend = true
		}
	})
	if spend && !priced || priced && (opts.CallMicros < 0 || opts.CallMicros > opts.SpendMicros) {
		return nil, errors.New("set a nonnegative --call-micros and sufficient --spend-micros, or omit both to skip the currency cap")
	}
	router, err := model.Load(flags.models)
	if errors.Is(err, model.ErrNoModel) && !priced {
		opts.Deterministic = true
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if _, err = router.Describe(model.Planning); err != nil {
		return nil, err
	}
	if opts.Calls == 0 {
		return nil, errors.New("set a positive --calls limit or use --deterministic")
	}
	return router, nil
}

func playtest(ctx context.Context, flags *options, name string, opts shift.Options) error {
	if flags.all && name != "" || flags.game != "" {
		return errors.New("choose one positional game or --all, without --game")
	}
	var invalid bool
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "all", "style", "share-persona", "profile", "headless", "models", "calls", "call-micros", "spend-micros", "duration", "turns", "retreat-hp", "deterministic", "file", "buy-region":
		case "character", "galaxy":
			invalid = invalid || flags.all
		default:
			invalid = true
		}
	})
	if invalid {
		return errors.New("use the single-objective --game form for registration, resume, healing and custom orders. Omit character and galaxy with --all")
	}
	if !shift.ValidStyle(flags.style) {
		return errors.New("choose --style persona, cautious, bold or merchant")
	}
	p, err := profile.Load(flags.profile)
	if err != nil {
		return err
	}
	games, err := dailyGames(p.Games, name, flags.all)
	if err != nil {
		return err
	}
	router, err := dailyPlanner(flags, &opts)
	if err != nil {
		return err
	}
	b, err := link.ConnectProfile(ctx, p)
	if err != nil {
		return err
	}
	defer b.Close()
	if !b.JobTools() {
		return errors.New("board lacks compatible seat or activity tools")
	}
	if router != nil {
		router = router.WithBoardKey(b.UsesKey)
	}
	opts.Started = func(id string) error { _, err := fmt.Fprintln(os.Stderr, "Visit", id); return err }
	opts.Propose = func(text string) error { _, err := fmt.Fprintln(os.Stderr, text); return err }
	out := output(ctx)
	var failures []error
	for _, id := range games {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !opts.Deterministic && (opts.Calls == 0 || router.Remaining(model.Planning) == 0 || opts.CallMicros > opts.SpendMicros) {
			failures = append(failures, model.ErrBudget)
			break
		}
		job := opts
		job.Game = id
		fmt.Fprintln(out, "Playtesting", safeText(id))
		r, e := shift.Playtest(ctx, b, p, job, flags.style, router)
		if r.ID != "" {
			fmt.Fprintln(out, r)
		}
		opts.Calls -= r.Calls
		if opts.CallMicros > 0 {
			opts.SpendMicros -= int64(r.Calls) * opts.CallMicros
		}
		if e != nil {
			failures = append(failures, fmt.Errorf("%s: %w", safeText(id), e))
		}
		busyBeforeEntry := r.Console.Reason == console.Busy && !r.Console.OpenReady
		if errors.Is(e, journal.ErrPending) || r.Console.Pending || r.ID != "" && !r.Console.Closed && !busyBeforeEntry {
			break
		}
	}
	return errors.Join(failures...)
}
