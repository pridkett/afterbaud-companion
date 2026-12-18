package main

import (
	"context"
	"errors"
	"fmt"

	"afterbaud-companion/internal/model"
)

func init() {
	register("model", "Inspect a model route or send one test question", modelCommand)
}

func modelCommand(ctx context.Context, args []string) error {
	if len(args) == 0 || (args[0] != "show" && args[0] != "check") {
		return errors.New("use companion model show or companion model check")
	}
	flags := optionsFor("model " + args[0])
	if err := parseFlags(flags.FlagSet, args[1:]); err != nil {
		return err
	}
	r, err := model.Load(flags.models)
	if err != nil {
		return err
	}
	description, err := r.Describe(model.Task(flags.task))
	if err != nil {
		return err
	}
	out := output(ctx)
	fmt.Fprintln(out, out.paint("36", description))
	if args[0] == "show" {
		return nil
	}
	fmt.Fprintln(out, out.paint("33", "Sending one synthetic request with the task instructions and fictional data. No board connection."))
	if err := r.Check(ctx, model.Task(flags.task)); err != nil {
		return err
	}
	fmt.Fprintln(out, out.paint("1;32", "Model check passed."))
	return nil
}
