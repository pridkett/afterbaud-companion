package cli

import (
	"context"
	"errors"
	"fmt"
	"os"

	"afterbaud-companion/internal/config"
)

func init() {
	register("config", "Find, create or inspect private TOML settings", configCommand)
}

func configCommand(ctx context.Context, args []string) error {
	out := output(ctx)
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
		fmt.Fprintln(out, out.paint("1;36", "Settings file:"), path)
		fmt.Fprintln(out, out.paint("1;35", "Defaults before player and model profiles:"))
		for _, field := range []struct {
			name, env string
			set       bool
		}{
			{"board.url", "AFTERBAUD_MCP_URL", cfg.BoardURL != ""},
			{"board.token", "AFTERBAUD_MCP_TOKEN", cfg.BoardKey.Ref() == config.BoardRef},
			{"model.api", "COMPANION_MODEL_API", cfg.ModelAPI != ""},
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
			style := "32"
			if source == "unset" {
				style = "33"
			}
			fmt.Fprintf(out, "  %-21s %s\n", field.name, out.paint(style, source))
		}
		fmt.Fprintf(out, "  %-21s %t\n", "dashboard.auto_listen", cfg.AutoListen)
	case len(args) == 1 && args[0] == "path":
		fmt.Fprintln(out, path)
	case args[0] == "init":
		flags := optionsFor("config init")
		if err := parseFlags(flags.FlagSet, args[1:]); err != nil {
			return err
		}
		if err := config.Init(path, flags.force); err != nil {
			return err
		}
		fmt.Fprintln(out, out.paint("1;32", "Edit"), path)
	default:
		return errors.New("use companion config, config path or config init [--force]")
	}
	return nil
}
