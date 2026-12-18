package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"afterbaud-companion/internal/config"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/shift"
)

func init() {
	register("init", "Pair a board account and choose games for a profile", func(ctx context.Context, args []string) error {
		return setup(ctx, args, os.Stdin, output(ctx).Writer)
	})
	register("scan", "List game IDs, permissions and available tools", scan)
}

func openBoard(ctx context.Context, name string) (*link.Board, *profile.Profile, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	implicit := name == ""
	if implicit {
		name = "default"
	}
	p, err := profile.Load(name)
	if implicit && errors.Is(err, os.ErrNotExist) {
		cfg, err := config.Load()
		if err != nil {
			return nil, nil, err
		}
		if cfg.BoardURL == "" {
			return nil, nil, errors.New("set board.url with companion config init or set AFTERBAUD_MCP_URL to your board's /mcp endpoint")
		}
		key, err := cfg.BoardKey.Resolve(cfg.BoardURL)
		if err != nil {
			return nil, nil, err
		}
		b, err := link.Connect(ctx, cfg.BoardURL, key)
		return b, nil, err
	}
	if err != nil {
		return nil, nil, err
	}
	b, err := link.ConnectProfile(ctx, p)
	if err != nil {
		return nil, nil, err
	}
	return b, &p, nil
}

func scan(ctx context.Context, args []string) error {
	flags := optionsFor("scan")
	if err := parseFlags(flags.FlagSet, args); err != nil {
		return err
	}
	b, _, err := openBoard(ctx, flags.profile)
	if err != nil {
		return err
	}
	defer b.Close()
	showCatalog(output(ctx), b)
	return nil
}

func showCatalog(w display, b *link.Board) {
	rows := b.CatalogWithSolo(shift.Solo)
	if len(rows) == 0 {
		fmt.Fprintln(w, w.paint("33", "No game grants found. Check the player key."))
	}
	for _, row := range rows {
		safe := strings.Map(func(r rune) rune {
			if r < 32 || r > 126 {
				return '?'
			}
			return r
		}, row)
		id, rest, ok := strings.Cut(safe, "  ")
		if ok {
			safe = w.paint("1;36", id) + "  " + rest
		}
		fmt.Fprintln(w, safe)
	}
}

func setup(ctx context.Context, args []string, in io.Reader, writer io.Writer) error {
	out := output(ctx)
	out.Writer = writer
	flags := optionsFor("init")
	if err := parseFlags(flags.FlagSet, args); err != nil {
		return err
	}
	if flags.url == "" || flags.keyRef == "" {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		if flags.url == "" {
			flags.url = cfg.BoardURL
		}
		if flags.keyRef == "" {
			flags.keyRef = cfg.BoardKey.Ref()
		}
	}
	scanner := bufio.NewScanner(in)
	prompt := func(label string, value *string) error {
		fmt.Fprint(out, out.paint("36", label)+" ")
		if !scanner.Scan() {
			return errors.New("setup canceled")
		}
		if s := strings.TrimSpace(scanner.Text()); s != "" {
			*value = s
		}
		return nil
	}
	if !flags.headless {
		if err := prompt("Board /mcp URL (Enter uses configured URL)", &flags.url); err != nil {
			return err
		}
		if err := prompt("Key reference config:board, env:NAME or keychain:NAME (Enter uses configured reference, never paste a key)", &flags.keyRef); err != nil {
			return err
		}
	}
	if err := profile.ValidateEndpoint(flags.url); err != nil {
		return err
	}
	if err := profile.ValidateBoardRef(flags.keyRef); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	key, err := profile.EndpointSecret(ctx, flags.keyRef, flags.url)
	if err != nil {
		return err
	}
	b, err := link.Connect(ctx, flags.url, key)
	if err != nil {
		return err
	}
	defer b.Close()
	board, account := b.Identity()
	if board == "" || account == "" {
		return errors.New("board lacks verified identities. Upgrade Afterbaud or use scan/listen without a profile")
	}
	showCatalog(out, b)
	if !flags.headless && flags.games == "" {
		if err := prompt("Installation IDs to enable (comma-separated)", &flags.games); err != nil {
			return err
		}
	}
	p := profile.Profile{Endpoint: flags.url, KeyRef: flags.keyRef, BoardID: board, AccountID: account}
	for id := range strings.SplitSeq(flags.games, ",") {
		id = strings.TrimSpace(id)
		if !b.Enabled(id) {
			return errors.New("choose authorized installation IDs with -games or check the player grant")
		}
		p.Games = append(p.Games, id)
	}
	if err := profile.Create(flags.profile, p); err != nil {
		return err
	}
	fmt.Fprintln(out, out.paint("1;32", "Saved player profile"), flags.profile)
	return nil
}
