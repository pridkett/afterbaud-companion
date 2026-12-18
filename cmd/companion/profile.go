package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"afterbaud-companion/internal/config"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/profile"
)

func init() {
	register("init", "companion init [-profile NAME] [-headless -games IDS]  Save a player profile", func(ctx context.Context, args []string) error {
		return setup(ctx, args, os.Stdin, os.Stdout)
	})
	register("scan", "companion scan [-profile NAME]  Check board grants and tools", scan)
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
	flags := flag.NewFlagSet("scan", flag.ContinueOnError)
	name := flags.String("profile", "", "saved player profile")
	if err := parseFlags(flags, args); err != nil {
		return err
	}
	b, _, err := openBoard(ctx, *name)
	if err != nil {
		return err
	}
	defer b.Close()
	showCatalog(os.Stdout, b)
	return nil
}

func showCatalog(w io.Writer, b *link.Board) {
	rows := b.Catalog()
	if len(rows) == 0 {
		fmt.Fprintln(w, "No game grants found. Check the player key.")
	}
	for _, row := range rows {
		fmt.Fprintln(w, strings.Map(func(r rune) rune {
			if r < 32 || r > 126 {
				return '?'
			}
			return r
		}, row))
	}
}

func setup(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	flags := flag.NewFlagSet("init", flag.ContinueOnError)
	name := flags.String("profile", "default", "new player profile")
	headless := flags.Bool("headless", false, "disable prompts")
	endpoint := flags.String("url", "", "board /mcp URL (defaults to AFTERBAUD_MCP_URL or board.url)")
	ref := flags.String("key-ref", "", "config:board, env:NAME or keychain:NAME, never the key itself")
	games := flags.String("games", "", "comma-separated installation IDs")
	if err := parseFlags(flags, args); err != nil {
		return err
	}

	if *endpoint == "" || *ref == "" {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		if *endpoint == "" {
			*endpoint = cfg.BoardURL
		}
		if *ref == "" {
			*ref = cfg.BoardKey.Ref()
		}
	}
	scanner := bufio.NewScanner(in)
	prompt := func(label string, value *string) error {
		fmt.Fprint(out, label+" ")
		if !scanner.Scan() {
			return errors.New("setup canceled")
		}
		if s := strings.TrimSpace(scanner.Text()); s != "" {
			*value = s
		}
		return nil
	}
	if !*headless {
		if err := prompt("Board /mcp URL (Enter uses configured URL)", endpoint); err != nil {
			return err
		}
		if err := prompt("Key reference config:board, env:NAME or keychain:NAME (Enter uses configured reference, never paste a key)", ref); err != nil {
			return err
		}
	}
	if err := profile.ValidateEndpoint(*endpoint); err != nil {
		return err
	}
	if err := profile.ValidateBoardRef(*ref); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	key, err := profile.EndpointSecret(ctx, *ref, *endpoint)
	if err != nil {
		return err
	}
	b, err := link.Connect(ctx, *endpoint, key)
	if err != nil {
		return err
	}
	defer b.Close()
	board, account := b.Identity()
	if board == "" || account == "" {
		return errors.New("board lacks verified identities. Upgrade Afterbaud or use scan/listen without a profile")
	}
	showCatalog(out, b)
	if !*headless && *games == "" {
		if err := prompt("Installation IDs to enable (comma-separated)", games); err != nil {
			return err
		}
	}
	p := profile.Profile{Endpoint: *endpoint, KeyRef: *ref, BoardID: board, AccountID: account}
	for id := range strings.SplitSeq(*games, ",") {
		id = strings.TrimSpace(id)
		if !b.Enabled(id) {
			return errors.New("choose authorized installation IDs with -games or check the player grant")
		}
		p.Games = append(p.Games, id)
	}
	if err := profile.Create(*name, p); err != nil {
		return err
	}
	fmt.Fprintln(out, "Saved player profile", *name)
	return nil
}
