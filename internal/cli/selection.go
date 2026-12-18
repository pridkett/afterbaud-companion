package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"

	"afterbaud-companion/internal/profile"
	"golang.org/x/term"
)

func (o *options) playerFlags() {
	o.StringVar(&o.profile, "profile", "", "Override the saved profile `name`. A single profile is selected automatically.")
	o.BoolVar(&o.headless, "headless", false, "Never prompt for a profile or game. Specify ambiguous choices explicitly.")
}

// Resolve only after parsing so help and malformed arguments never prompt.
// A pipe can carry a notebook or report, so never use it for a menu.
func (o *options) parse(ctx context.Context, args []string) error {
	if err := parseFlags(o.FlagSet, args); err != nil {
		return err
	}
	if o.profile != "" {
		return nil
	}
	names, err := profile.Names()
	if err != nil {
		return err
	}
	if len(names) == 0 {
		switch o.Name() {
		case "scan", "listen", "skill", "night preview":
			return nil
		case "init":
			o.profile = "default"
		default:
			return errors.New("no saved profiles. Run companion init first")
		}
		return nil
	}
	o.profile, err = o.choose(ctx, "profile", names)
	return err
}

func (o *options) choose(ctx context.Context, kind string, choices []string) (string, error) {
	switch len(choices) {
	case 0:
		return "", fmt.Errorf("no available %s for %s", kind, o.Name())
	case 1:
		return choices[0], nil
	}
	if o.headless || !output(ctx).interactive || !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", fmt.Errorf("multiple %ss available. Specify --%s", kind, kind)
	}
	ui := setupUI{display: output(ctx), in: os.Stdin}
	return ui.pick(kind, choices)
}

func (ui setupUI) pick(kind string, choices []string) (string, error) {
	ui.heading("Choose a " + kind)
	for i, choice := range choices {
		fmt.Fprintf(ui, "  %d. %s\n", i+1, safeText(choice))
	}
	for {
		value, err := ui.ask("Enter a number or "+kind+" name:", false)
		if err != nil {
			return "", errors.New("selection canceled")
		}
		if n, err := strconv.Atoi(value); err == nil && n >= 1 && n <= len(choices) {
			return choices[n-1], nil
		}
		if slices.Contains(choices, value) {
			return value, nil
		}
		fmt.Fprintln(ui, "Choose one of the listed options.")
	}
}

func (o *options) loadPlayer(ctx context.Context) (profile.Profile, error) {
	p, err := profile.Load(o.profile)
	if err != nil || o.Lookup("game") == nil {
		return p, err
	}
	if o.game == "" {
		o.game, err = o.choose(ctx, "game", p.Games)
	} else if !slices.Contains(p.Games, o.game) {
		return p, errors.New("select an enabled installation")
	}
	return p, err
}
