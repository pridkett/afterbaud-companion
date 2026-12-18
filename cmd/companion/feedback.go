package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"afterbaud-companion/internal/feedback"
)

func init() {
	register("feedback", "Collect board activity in a separate SysOp process", manageFeedback)
}

func manageFeedback(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] != "fetch" {
		return errors.New("choose feedback fetch")
	}
	flags := optionsFor("feedback fetch")
	if err := parseFlags(flags.FlagSet, args[1:]); err != nil {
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
