package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"

	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/outbox"
	"afterbaud-companion/internal/profile"
)

func init() {
	register("outbox", "Review, send or reconcile an approved checkout", func(ctx context.Context, args []string) error {
		return manageOutbox(ctx, args, os.Stdout)
	})
}

func manageOutbox(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("choose outbox day, review, send, reconcile or retry")
	}
	submit := map[string]func(context.Context, outbox.Board, profile.Profile, string) (outbox.Status, error){
		"send": outbox.Submit, "retry": outbox.Retry, "reconcile": outbox.Reconcile,
	}[args[0]]
	if submit == nil && args[0] != "review" && args[0] != "day" {
		return errors.New("unknown outbox command")
	}
	flags := optionsFor("outbox " + args[0])
	if err := parseFlags(flags.FlagSet, args[1:]); err != nil {
		return err
	}
	p, err := profile.Load(flags.profile)
	if err != nil {
		return err
	}
	if args[0] == "day" {
		b, err := link.ConnectProfile(ctx, p)
		if err != nil {
			return err
		}
		defer b.Close()
		day, err := b.BoardDay(ctx, flags.game)
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, day+"\n")
		return err
	}
	status, err := outbox.Review(p, flags.id)
	if err != nil {
		return err
	}
	if submit != nil && status.Filed < status.Total {
		b, connectErr := link.ConnectProfile(ctx, p)
		if connectErr != nil {
			return connectErr
		}
		defer b.Close()
		status, err = submit(ctx, b, p, flags.id)
	}
	return errors.Join(err, json.NewEncoder(out).Encode(status))
}
