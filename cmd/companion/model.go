package main

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"afterbaud-companion/internal/model"
)

func init() {
	register("model", "companion model show|check [-models FILE] [-task hints|planning|summaries]  Inspect or test a model route", modelCommand)
}

func modelCommand(ctx context.Context, args []string) error {
	if len(args) == 0 || (args[0] != "show" && args[0] != "check") {
		return errors.New("use companion model show or companion model check")
	}
	flags := flag.NewFlagSet("model", flag.ContinueOnError)
	path := flags.String("models", "", "model profiles JSON file (defaults to COMPANION_MODELS)")
	task := flags.String("task", "hints", "hints, planning or summaries")
	if err := parseFlags(flags, args[1:]); err != nil {
		return err
	}
	r, err := model.Load(*path)
	if err != nil {
		return err
	}
	description, err := r.Describe(model.Task(*task))
	if err != nil {
		return err
	}
	fmt.Println(description)
	if args[0] == "show" {
		return nil
	}
	fmt.Println("Sending one synthetic request with the task instructions and fictional data. No board connection.")
	if err := r.Check(ctx, model.Task(*task)); err != nil {
		return err
	}
	fmt.Println("Model check passed.")
	return nil
}
