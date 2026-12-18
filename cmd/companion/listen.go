package main

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/service"
)

func init() {
	register("listen", "companion listen [-profile NAME] [-models FILE] [-limit 10]  Answer private Exultimate questions", listenCommand)
}

func listenCommand(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("listen", flag.ContinueOnError)
	name := flags.String("profile", "", "saved player profile")
	path := flags.String("models", "", "model profiles JSON file (defaults to COMPANION_MODELS)")
	limit := flags.Int("limit", 10, "maximum model calls in this run")
	if err := parseFlags(flags, args); err != nil {
		return err
	}
	if *limit < 1 {
		return errors.New("provide a positive call limit")
	}
	r, err := model.LoadForListen(*path, *limit)
	if err != nil {
		return err
	}
	description, err := r.Describe(model.Hints)
	if err != nil {
		return err
	}
	lock, err := service.Claim(*name)
	if err != nil {
		return err
	}
	defer lock.Close()
	fmt.Println(description)
	b, _, err := openBoard(ctx, *name)
	if err != nil {
		return err
	}
	defer b.Close()
	return b.Listen(ctx, r, *limit, func(m string) { fmt.Println(m) })
}
