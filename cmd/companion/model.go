package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"

	"afterbaud-companion/internal/model"
)

func init() {
	register("model", "Inspect, test or compare model routes", modelCommand)
}

func modelCommand(ctx context.Context, args []string) error {
	if len(args) == 0 || (args[0] != "show" && args[0] != "check" && args[0] != "compare") {
		return errors.New("use companion model show, check or compare")
	}
	flags := optionsFor("model " + args[0])
	if err := parseFlags(flags.FlagSet, args[1:]); err != nil {
		return err
	}
	if args[0] == "compare" {
		return compareModels(ctx, flags)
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
	m, err := r.Measure(ctx, model.Task(flags.task))
	printMeasurement(out, flags.task, "reported", m, err)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, out.paint("1;32", "Model check passed."))
	return nil
}

func compareModels(ctx context.Context, flags *options) error {
	tasks := []model.Task{model.Hints, model.Planning, model.Summaries}
	out := output(ctx)
	if !flags.live {
		if flags.models != "" {
			return errors.New("offline comparison uses built-in fixtures only. Remove -models or opt into billable requests with -live")
		}
		fmt.Fprintln(out, "Offline replay. Synthetic token counts and prices. Time measures local processing only.")
		for _, api := range []string{"chat", "messages", "responses"} {
			for _, task := range tasks {
				m, err := model.Replay(ctx, api, task)
				printMeasurement(out, api+"/"+string(task), "fixture", m, err)
				if err != nil {
					return err
				}
			}
		}
		return nil
	}
	if flags.models == "" {
		return errors.New("live comparison requires an explicit -models file")
	}
	r, err := model.Load(flags.models)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		description, err := r.Describe(task)
		if err != nil {
			return err
		}
		fmt.Fprintln(out, description)
	}
	fmt.Fprintln(out, "Sending up to three potentially billable fictional requests. No board connection.")
	for _, task := range tasks {
		m, err := r.Measure(ctx, task)
		printMeasurement(out, string(task), "reported", m, err)
		if err != nil {
			return err
		}
	}
	return nil
}

func printMeasurement(out io.Writer, label, source string, m model.Measurement, err error) {
	tokens := func(n *int) string {
		if n == nil {
			return "?"
		}
		return strconv.Itoa(*n)
	}
	cost := "unknown"
	if m.EstimatedUSD != nil {
		cost = fmt.Sprintf("$%.8f", *m.EstimatedUSD)
	}
	match := "miss"
	if err != nil {
		match = "error"
	} else if m.Matched {
		match = "match"
	}
	fmt.Fprintf(out, "%s  %s  %s tokens in/out %s/%s  estimated cost %s  expected answer %s\n", label, m.Elapsed, source, tokens(m.Usage.Input), tokens(m.Usage.Output), cost, match)
}
