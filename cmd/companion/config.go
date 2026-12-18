package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"afterbaud-companion/internal/config"
)

func init() {
	register("config", "companion config [path|init [--force]]  Inspect defaults or create private TOML settings", configCommand)
}

func configCommand(_ context.Context, args []string) error {
	path, err := config.Path()
	if err != nil {
		return err
	}
	switch {
	case len(args) == 0:
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		fmt.Println("Settings file:", path)
		fmt.Println("Defaults before player and model profiles:")
		for _, field := range []struct {
			name, env string
			set       bool
		}{
			{"board.url", "AFTERBAUD_MCP_URL", cfg.BoardURL != ""},
			{"board.token", "AFTERBAUD_MCP_TOKEN", cfg.BoardKey.Ref() == config.BoardRef},
			{"model.url", "COMPANION_MODEL_URL", cfg.ModelURL != ""},
			{"model.name", "COMPANION_MODEL", cfg.ModelName != ""},
			{"model.key", "COMPANION_MODEL_KEY", cfg.ModelKey.Ref() == config.ModelRef},
		} {
			source := "unset"
			if os.Getenv(field.env) != "" {
				source = field.env
			} else if field.set {
				source = "config file"
			}
			fmt.Printf("  %-12s %s\n", field.name, source)
		}
	case len(args) == 1 && args[0] == "path":
		fmt.Println(path)
	case args[0] == "init":
		flags := flag.NewFlagSet("config init", flag.ContinueOnError)
		force := flags.Bool("force", false, "replace existing settings with a blank template")
		if err := parseFlags(flags, args[1:]); err != nil {
			return err
		}
		if err := config.Init(path, *force); err != nil {
			return err
		}
		fmt.Println("Edit", path)
	default:
		return errors.New("use companion config, config path or config init [--force]")
	}
	return nil
}
