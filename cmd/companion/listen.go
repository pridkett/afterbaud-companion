package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"afterbaud-companion/internal/link"
)

func init() {
	register("listen", "companion listen [-profile NAME] [-limit 10]  Answer private Exultimate questions", listenCommand)
}

func listenCommand(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("listen", flag.ContinueOnError)
	name := flags.String("profile", "", "saved player profile")
	limit := flags.Int("limit", 10, "maximum model calls in this run")
	if err := parseFlags(flags, args); err != nil {
		return err
	}
	b, _, err := openBoard(ctx, *name)
	if err != nil {
		return err
	}
	defer b.Close()
	model := link.Model{URL: os.Getenv("COMPANION_MODEL_URL"), Name: os.Getenv("COMPANION_MODEL"), Key: os.Getenv("COMPANION_MODEL_KEY")}
	return b.Listen(ctx, model, *limit, func(m string) { fmt.Println(m) })
}
