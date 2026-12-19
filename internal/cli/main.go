package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"

	"afterbaud-companion/internal/deck"
)

// Main runs the Companion CLI for both build paths.
func Main(buildVersion, buildRevision string) {
	version, revision = buildVersion, buildRevision
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	mode, args, err := globalOptions(os.Args[1:])
	if err == nil {
		err = dispatch(ctx, args, terminal(os.Stdout, mode))
	}
	if err != nil && ctx.Err() == nil {
		diagnostic(terminal(os.Stderr, mode), args, err)
		os.Exit(1)
	}
}

type command struct {
	summary string
	run     func(context.Context, []string) error
}

var commands = map[string]command{}

func register(name, summary string, run func(context.Context, []string) error) {
	if _, exists := commands[name]; exists {
		panic("duplicate command: " + name)
	}
	commands[name] = command{summary, run}
}

var version, revision string

func init() {
	register("version", "Show the build version, commit, target and Go toolchain", func(ctx context.Context, args []string) error {
		if err := parseFlags(optionsFor("version").FlagSet, args); err != nil {
			return err
		}
		_, err := fmt.Fprintf(output(ctx), "companion %s %s %s/%s %s\n", version, revision, runtime.GOOS, runtime.GOARCH, runtime.Version())
		return err
	})
	register("demo", "Explore the offline dashboard and its keyboard controls", func(_ context.Context, args []string) error {
		flags := optionsFor("demo")
		if err := parseFlags(flags.FlagSet, args); err != nil {
			return err
		}
		return deck.Run(flags.kitty)
	})
}

// Do not echo invalid arguments. A mistaken flag could contain a secret.
func parseFlags(flags *flag.FlagSet, args []string) error {
	flags.SetOutput(io.Discard)
	if err := flags.Parse(args); err != nil || (flags.Name() != "ask" && flags.NArg() != 0) {
		if errors.Is(err, flag.ErrHelp) {
			return flag.ErrHelp
		}
		return errors.New("invalid arguments")
	}
	// An empty override from a script must never silently select a target.
	var invalid error
	flags.Visit(func(f *flag.Flag) {
		if (f.Name == "profile" || f.Name == "game") && strings.TrimSpace(f.Value.String()) == "" {
			invalid = fmt.Errorf("--%s needs a value", f.Name)
		}
	})
	return invalid
}

func run(ctx context.Context, args []string) error {
	mode, args, err := globalOptions(args)
	if err != nil {
		return err
	}
	return dispatch(ctx, args, terminal(os.Stdout, mode))
}

func globalOptions(args []string) (string, []string, error) {
	mode := "auto"
	for len(args) > 0 {
		switch {
		case args[0] == "--no-color":
			mode = "never"
		case strings.HasPrefix(args[0], "--color="):
			mode = strings.TrimPrefix(args[0], "--color=")
		case args[0] == "--color":
			if len(args) == 1 {
				return "auto", nil, errors.New("choose --color=auto, always or never")
			}
			args = args[1:]
			mode = args[0]
		default:
			return mode, args, nil
		}
		if mode != "auto" && mode != "never" && mode != "always" {
			return "auto", nil, errors.New("choose --color=auto, always or never")
		}
		args = args[1:]
	}
	return mode, args, nil
}

func helpFlag(s string) bool { return s == "-h" || s == "--help" || s == "-help" }

func dispatch(ctx context.Context, args []string, out display) error {
	if len(args) == 0 {
		if !out.interactive {
			out.overview()
			return nil
		}
		return home(context.WithValue(ctx, displayKey{}, out))
	}
	cmd, rest := args[0], args[1:]
	if cmd == "--version" {
		cmd = "version"
	}
	if cmd == "help" || helpFlag(cmd) {
		return out.help(strings.Join(rest, " "))
	}
	c, ok := commands[cmd]
	if !ok {
		return errors.New("unknown command")
	}
	topic, tail := commandTopic(cmd, rest)
	if (len(tail) > 0 && helpFlag(tail[0])) || (len(rest) == 0 && cmd != "config" && len(children[cmd]) > 0) {
		return out.help(topic)
	}
	err := c.run(context.WithValue(ctx, displayKey{}, out), rest)
	if errors.Is(err, flag.ErrHelp) {
		return out.help(topic)
	}
	return err
}

func commandTopic(cmd string, args []string) (string, []string) {
	if len(args) > 0 {
		name := cmd + " " + args[0]
		if _, ok := pages[name]; ok {
			return name, args[1:]
		}
	}
	return cmd, args
}

func diagnostic(out display, args []string, err error) {
	fmt.Fprintln(out, out.paint("1;31", "Error"), err)
	topic := ""
	if len(args) > 0 {
		if _, ok := commands[args[0]]; ok {
			name, _ := commandTopic(args[0], args[1:])
			topic = " " + name
		}
	}
	if topic != " model check" {
		fmt.Fprintln(out, "Try", out.paint("36", "companion help"+topic))
	}
}
