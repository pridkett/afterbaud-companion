package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"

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
	if opts.Turns < 1 || opts.Turns > 480 || opts.Duration <= 0 || opts.RetreatHP < 0 || opts.Calls < 0 || opts.SpendMicros < 0 {
		return errors.New("invalid playtest budget")
	}
	p, err := profile.Load(flags.profile)
	if err != nil {
		return err
	}
	games, err := dailyGames(p.Games, name, flags.all)
	if err != nil {
		return err
	}
	// Local strategies require neither an inference service nor permission
	// to spend money. A planning route still needs explicit cost bounds.
	if flags.models == "" && opts.CallMicros < 0 {
		opts.Deterministic = true
	}
	if opts.SharePersona && (opts.Deterministic || flags.style != "persona") {
		return errors.New("--share-persona requires model planning with the saved persona")
	}
	var router *model.Router
	if !opts.Deterministic {
		if opts.Calls == 0 || opts.CallMicros < 0 || opts.CallMicros > opts.SpendMicros {
			return errors.New("authorize planning with --call-micros and a sufficient --spend-micros budget")
		}
		router, err = model.Load(flags.models)
		if err != nil {
			return err
		}
		if _, err = router.Describe(model.Planning); err != nil {
			return err
		}
	} else if flags.models != "" {
		return errors.New("choose either --models or --deterministic")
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
		if !opts.Deterministic {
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
