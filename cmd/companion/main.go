package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"afterbaud-companion/internal/deck"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type command struct {
	usage string
	run   func(context.Context, []string) error
}

var commands = map[string]command{}

func register(name, usage string, run func(context.Context, []string) error) {
	if _, exists := commands[name]; exists {
		panic("duplicate command: " + name)
	}
	commands[name] = command{usage, run}
}

func init() {
	register("demo", "companion demo [-kitty]    Offline terminal study (default)", func(_ context.Context, args []string) error {
		flags := flag.NewFlagSet("demo", flag.ContinueOnError)
		graphics := flags.Bool("kitty", false, "use Kitty graphics for the banner")
		if err := parseFlags(flags, args); err != nil {
			return err
		}
		return deck.Run(*graphics)
	})
}

// Do not echo invalid arguments. A mistaken flag could contain a secret.
func parseFlags(flags *flag.FlagSet, args []string) error {
	flags.SetOutput(io.Discard)
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		flags.SetOutput(os.Stderr)
		flags.PrintDefaults()
		if errors.Is(err, flag.ErrHelp) {
			return flag.ErrHelp
		}
		return errors.New("invalid arguments")
	}
	return nil
}

func run(ctx context.Context, args []string) error {
	cmd := "demo"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	if c, ok := commands[cmd]; ok {
		err := c.run(ctx, args)
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(commands)) {
		fmt.Println(commands[name].usage)
	}
	if cmd != "help" && cmd != "-h" && cmd != "--help" {
		return errors.New("unknown command")
	}
	return nil
}
