package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"afterbaud-companion/internal/journal"
	"afterbaud-companion/internal/policy"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/shift"
)

func init() {
	register("journal", "Review recent receipts and pending game actions offline", func(_ context.Context, args []string) error {
		return showJournal(args, os.Stdout)
	})
}

func showJournal(args []string, out io.Writer) error {
	flags := optionsFor("journal")
	if err := parseFlags(flags.FlagSet, args); err != nil {
		return err
	}
	p, err := profile.Load(flags.profile)
	if err != nil {
		return err
	}
	if !slices.Contains(p.Games, flags.game) {
		return errors.New("select an enabled installation")
	}
	j, err := journal.Open(policy.Target{Board: p.BoardID, Account: p.AccountID, Game: flags.game, Character: shift.CharacterKey(flags.galaxy, flags.character)})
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
