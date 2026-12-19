package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/service"
)

func init() {
	register("run", "Keep a named helper available for invitations", runCommand)
	for verb, summary := range map[string]string{
		"status": "Read the state of a local helper",
		"pause":  "Cancel current work and leave the board",
		"resume": "Reconnect with the remaining call budget",
		"stop":   "Release the helper and end its process",
	} {
		register(verb, summary, func(ctx context.Context, args []string) error {
			flags := optionsFor(verb)
			if err := flags.parse(ctx, args); err != nil {
				return err
			}
			state, err := service.Control(ctx, flags.profile, verb)
			if err != nil {
				return err
			}
			out := output(ctx)
			style := "1;32"
			if state == "paused" || state == "away" || state == "stopped" {
				style = "1;33"
			}
			fmt.Fprintln(out, out.paint(style, state))
			if state != "stopped" {
				fmt.Fprintln(out, "Service stays running when this client closes. Use stop to end it.")
			}
			return nil
		})
	}
}

func runCommand(ctx context.Context, args []string) error {
	flags := optionsFor("run")
	if err := flags.parse(ctx, args); err != nil {
		return err
	}
	if strings.TrimSpace(flags.name) == "" || len(flags.name) > 48 || strings.IndexFunc(flags.name, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return errors.New("choose a printable helper name of 1–48 bytes")
	}
	p, err := profile.Load(flags.profile)
	if err != nil {
		return err
	}
	if flags.game != "" {
		if !slices.Contains(p.Games, flags.game) {
			return errors.New("game not enabled in this profile")
		}
		p.Games = []string{flags.game}
	}
	m, err := model.Load(flags.models)
	if err != nil {
		return err
	}
	description, err := m.Describe(model.Hints)
	if err != nil {
		return err
	}
	out := output(ctx)
	fmt.Fprintln(out, out.paint("36", description))
	fmt.Fprintln(out, "Keep this process running. Use", out.paint("1", "companion stop"), "or Ctrl+C to end it.")
	helper := link.Helper{Profile: p, Name: flags.name, Model: m}
	return service.RunWithModels(ctx, flags.profile, helper.Serve, m)
}
