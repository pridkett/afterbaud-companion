package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"unicode"

	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/service"
)

func init() {
	register("run", "companion run [-profile NAME] [-name HELPER] [-models FILE]  Serve private questions", runCommand)
	for _, verb := range []string{"status", "pause", "resume", "stop"} {
		register(verb, "companion "+verb+" [-profile NAME]  Control the local service", func(ctx context.Context, args []string) error {
			flags := flag.NewFlagSet(verb, flag.ContinueOnError)
			name := flags.String("profile", "default", "saved player profile")
			if err := parseFlags(flags, args); err != nil {
				return err
			}
			state, err := service.Control(ctx, *name, verb)
			if err != nil {
				return err
			}
			fmt.Println(state)
			if state != "stopped" {
				fmt.Println("Service stays running when this client closes. Use stop to end it.")
			}
			return nil
		})
	}
}

func runCommand(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	name := flags.String("profile", "default", "saved player profile")
	device := flags.String("name", "Companion", "printable helper name shown in the game")
	path := flags.String("models", "", "model profiles JSON file (defaults to COMPANION_MODELS)")
	if err := parseFlags(flags, args); err != nil {
		return err
	}
	if strings.TrimSpace(*device) == "" || len(*device) > 48 || strings.IndexFunc(*device, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return errors.New("choose a printable helper name of 1–48 bytes")
	}
	p, err := profile.Load(*name)
	if err != nil {
		return err
	}
	m, err := model.Load(*path)
	if err != nil {
		return err
	}
	description, err := m.Describe(model.Hints)
	if err != nil {
		return err
	}
	fmt.Println(description)
	fmt.Println("Keep this process running. Use companion stop or Ctrl+C to end it.")
	helper := link.Helper{Profile: p, Name: *device, Model: m}
	return service.Run(ctx, *name, helper.Serve)
}
