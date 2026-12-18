package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"afterbaud-companion/internal/journal"
	"afterbaud-companion/internal/policy"
	"afterbaud-companion/internal/profile"
)

func init() {
	register("journal", "companion journal -game ID -character NAME [-profile NAME]  Review private action status offline", func(_ context.Context, args []string) error {
		return showJournal(args, os.Stdout)
	})
}

func showJournal(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("journal", flag.ContinueOnError)
	name := flags.String("profile", "default", "saved player profile")
	game := flags.String("game", "", "enabled installation ID")
	character := flags.String("character", "", "exact in-game character name")
	if err := parseFlags(flags, args); err != nil {
		return err
	}
	p, err := profile.Load(*name)
	if err != nil {
		return err
	}
	if !slices.Contains(p.Games, *game) {
		return errors.New("select an enabled installation")
	}
	j, err := journal.Open(policy.Target{Board: p.BoardID, Account: p.AccountID, Game: *game, Character: *character})
	if err != nil {
		return err
	}
	defer j.Close()
	started, receipts := j.Status()
	for _, r := range receipts {
		fmt.Fprintf(out, "%s  %s  %.12s\n", r.At.Format(time.RFC3339), r.Outcome, r.Digest)
	}
	if started.IsZero() {
		fmt.Fprintln(out, "No pending action.")
	} else {
		fmt.Fprintf(out, "Review required. Action pending since %s. Further writes blocked.\n", started.Format(time.RFC3339))
	}
	return nil
}
