package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"afterbaud-companion/internal/feedback"
)

func init() {
	register("feedback", "Collect SysOp activity and build daily feedback", manageFeedback)
}

func manageFeedback(ctx context.Context, args []string) error {
	if len(args) == 0 || (args[0] != "fetch" && args[0] != "build") {
		return errors.New("choose feedback fetch or feedback build")
	}
	flags := optionsFor("feedback " + args[0])
	if err := parseFlags(flags.FlagSet, args[1:]); err != nil {
		return err
	}
	if args[0] == "build" {
		written, err := feedback.Build(flags.root)
		for _, name := range written {
			fmt.Fprintln(output(ctx), "Wrote", name)
		}
		if err == nil && len(written) == 0 {
			fmt.Fprintln(output(ctx), "No daily files due.")
		}
		return err
	}
	b, err := feedback.Fetch(ctx, flags.root, flags.day)
	if b.Today == "" {
		return err
	}
	out := output(ctx)
	fmt.Fprintf(out, "Board day %s. Collected %d days.\n", b.Today, len(b.Days))
	for _, d := range b.Days {
		if len(d.Games) == 0 {
			fmt.Fprintln(out, d.Day, "quiet")
		} else {
			fmt.Fprintln(out, d.Day, "active")
		}
	}
	if len(b.Unrecoverable) > 0 {
		fmt.Fprintln(out, "Outside board history", strings.Join(b.Unrecoverable, ", "))
	}
	if len(b.Failed) > 0 {
		fmt.Fprintln(out, "Failed", strings.Join(b.Failed, ", "))
	}
	return err
}
