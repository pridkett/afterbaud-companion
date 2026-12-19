package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"afterbaud-companion/internal/config"
	"afterbaud-companion/internal/deck"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/shift"

	"golang.org/x/term"
)

func init() {
	register("init", "Set up a player profile and an optional LLM for hints and daily play", func(ctx context.Context, args []string) error {
		return setup(ctx, args, os.Stdin, output(ctx).Writer)
	})
	register("skill", "Show the installed game guide and available player reads", showSkill)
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

func showSkill(ctx context.Context, args []string) error {
	flags := optionsFor("skill")
	if err := flags.parse(ctx, args); err != nil {
		return err
	}
	b, _, err := openBoard(ctx, flags.profile)
	if err != nil {
		return err
	}
	defer b.Close()
	if flags.game == "" {
		flags.game, err = flags.choose(ctx, "game", b.SkillGames())
		if err != nil {
			return err
		}
	}
	skill, err := b.Skill(ctx, flags.game)
	if err != nil {
		return err
	}
	if skill.Title == "" {
		return errors.New("this worker does not publish a companion skill")
	}
	out := output(ctx)
	fmt.Fprintln(out, safeText(skill.Title))
	fmt.Fprintln(out, safeText(skill.Instructions))
	for _, t := range skill.Tools {
		fmt.Fprintln(out, t.Name, safeText(t.Description))
	}
	return nil
}

func scan(ctx context.Context, args []string) error {
	flags := optionsFor("scan")
	if err := flags.parse(ctx, args); err != nil {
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
	if w.interactive && w.width >= 56 {
		entries := b.GameAccess(shift.Solo)
		if len(entries) > 0 {
			fmt.Fprintln(w, w.paint("1;36", deck.AccessLine(link.Access{}, w.width, true)))
			for _, entry := range entries {
				fmt.Fprintln(w, safeText(deck.AccessLine(entry, w.width, false)))
				if entry.Note != "" {
					fmt.Fprintln(w, "  "+safeText(entry.Note))
				}
			}
			fmt.Fprintln(w, "Board hints depend on the in-game invite option.")
			return
		}
	}
	rows := b.CatalogWithSolo(shift.Solo)
	if len(rows) == 0 {
		fmt.Fprintln(w, w.paint("33", "No game grants found. Check the player key."))
	}
	for _, row := range rows {
		safe := safeText(row)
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
	if err := flags.parse(ctx, args); err != nil {
		return err
	}
	ui := setupUI{out, bufio.NewScanner(in), in}
	if p, err := profile.Load(flags.profile); err == nil {
		if !flags.headless && flags.url == "" && flags.games == "" && flags.keyRef == "" {
			out.title("Set up " + flags.profile)
			out.line("", "Already paired. Your board and games will stay as they are.", 2, false)
			return ui.setupModel(ctx, p)
		}
		return fmt.Errorf("profile %s already exists. Try companion scan --profile %s or choose a new name", flags.profile, flags.profile)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	explicit := flags.keyRef != ""
	if flags.url == "" || !explicit {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		if flags.url == "" {
			flags.url = cfg.BoardURL
		}
		if !explicit {
			flags.keyRef = cfg.BoardKey.Ref()
		}
	}
	if !flags.headless {
		out.title("Set up " + flags.profile)
		var err error
		flags.url, err = ui.boardURL(flags.url)
		if err != nil {
			return err
		}
	}
	if err := profile.ValidateEndpoint(flags.url); err != nil {
		return err
	}
	if err := profile.ValidateBoardRef(flags.keyRef); err != nil {
		return err
	}
	var key string
	var err error
	pasted := false
	if flags.headless || explicit {
		key, err = profile.EndpointSecret(ctx, flags.keyRef, flags.url)
	} else {
		key, pasted, err = ui.playerKey(ctx, flags)
		if pasted {
			flags.keyRef = "saved:" + flags.profile
		}
	}
	if err != nil {
		return err
	}
	initCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	b, err := link.Connect(initCtx, flags.url, key)
	cancel()
	if err != nil {
		if flags.headless {
			return err
		}
		return fmt.Errorf("%w. Check that Afterbaud is running and that the key has Player access. No profile saved", err)
	}
	defer b.Close()
	board, account := b.Identity()
	if board == "" || account == "" {
		return errors.New("board lacks verified identities. Upgrade Afterbaud or use scan/listen without a profile")
	}
	p := profile.Profile{Endpoint: flags.url, KeyRef: flags.keyRef, BoardID: board, AccountID: account}
	if flags.headless {
		showCatalog(out, b)
	}
	if !flags.headless && flags.games == "" {
		p.Games, err = ui.chooseGames(b, key)
		if err != nil {
			return err
		}
	} else {
		for id := range strings.SplitSeq(flags.games, ",") {
			id = strings.TrimSpace(id)
			if !b.Enabled(id) {
				return errors.New("choose authorized installation IDs with -games or check the player grant")
			}
			p.Games = append(p.Games, id)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var keyPath string
	if pasted {
		keyPath, err = config.SavePlayerKey(flags.profile, flags.url, key)
		if err != nil {
			return err
		}
	}
	if err := profile.Create(flags.profile, p); err != nil {
		if pasted {
			os.Remove(keyPath)
		}
		return err
	}
	fmt.Fprintln(out, out.paint("1;32", "Saved player profile"), flags.profile)
	if pasted {
		fmt.Fprintln(out, "Private key file:", keyPath)
	}
	if !flags.headless {
		out.line("", "Check your games with", 2, false)
		out.line("", companionCommand()+" scan --profile "+flags.profile, 2, true)
		return ui.setupModel(ctx, p)
	}
	return nil
}

func companionCommand() string {
	if os.Args[0] == "./bin/companion" || os.Args[0] == "./afterbaud-companion" || os.Args[0] == "afterbaud-companion" || os.Args[0] == "./companion" {
		return os.Args[0]
	}
	return "companion"
}

type setupUI struct {
	display
	scanner *bufio.Scanner
	in      io.Reader
}

func (ui setupUI) ask(label string, hidden bool) (string, error) {
	prompt := ui.paint("1;36", label) + " "
	if f, ok := ui.in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fd := int(f.Fd())
		state, err := term.MakeRaw(fd)
		if err != nil {
			return "", errors.New("cannot open terminal. Run init in an interactive terminal")
		}
		defer term.Restore(fd, state)
		tty := term.NewTerminal(struct {
			io.Reader
			io.Writer
		}{f, ui}, prompt)
		var value string
		if hidden {
			value, err = tty.ReadPassword(prompt)
		} else {
			value, err = tty.ReadLine()
		}
		if err != nil {
			return "", errors.New("setup canceled")
		}
		return strings.TrimSpace(value), nil
	}
	fmt.Fprint(ui, prompt)
	if !ui.scanner.Scan() {
		return "", errors.New("setup canceled")
	}
	return strings.TrimSpace(ui.scanner.Text()), nil
}

func (ui setupUI) boardURL(url string) (string, error) {
	ui.heading("1 / 4   Board")
	if url == "" {
		url = "http://localhost:8080/mcp"
	}
	ui.line("", "Press Enter to accept the address below, or type another one.", 2, false)
	ui.line("", "Example for a remote board: https://bbs.example.org/mcp", 2, false)
	for {
		label := "Board URL"
		if profile.ValidateEndpoint(url) == nil {
			label += " [" + url + "]"
		}
		value, err := ui.ask(label, false)
		if err != nil {
			return "", err
		}
		if value == "" {
			value = url
		}
		if err := profile.ValidateEndpoint(value); err != nil {
			fmt.Fprintln(ui, ui.paint("33", err.Error()))
			continue
		}
		return value, nil
	}
}

func (ui setupUI) playerKey(ctx context.Context, flags *options) (string, bool, error) {
	ui.heading("2 / 4   Player key")
	ui.line("", "In Afterbaud, press P, then 5, then A. Give the new key Player access to your games and copy it.", 2, false)
	ui.line("", "A pasted key goes only to the board. After setup it's saved in a private plaintext file for this profile.", 2, false)
	var existing string
	if flags.keyRef == config.BoardRef || os.Getenv("AFTERBAUD_MCP_TOKEN") != "" {
		source := "config.toml"
		if os.Getenv("AFTERBAUD_MCP_TOKEN") != "" {
			source = "AFTERBAUD_MCP_TOKEN"
		}
		var err error
		existing, err = profile.EndpointSecret(ctx, flags.keyRef, flags.url)
		if err == nil {
			ui.line("", "Press Enter to use the key from "+source+" instead.", 2, false)
		} else {
			ui.line("", "Couldn't use the key from "+source+" for this board. Paste a key below.", 2, false)
		}
	}
	for {
		value, err := ui.ask("Paste player key (hidden):", true)
		if err != nil {
			return "", false, err
		}
		if value != "" {
			return value, true, nil
		}
		if existing != "" {
			return existing, false, nil
		}
		ui.line("", "Paste a player key or press Ctrl+C to cancel.", 2, false)
	}
}

func (ui setupUI) chooseGames(b *link.Board, key string) ([]string, error) {
	ui.heading("3 / 4   Choose games")
	var ids []string
	for _, g := range b.Games() {
		if !b.Enabled(g.ID) {
			continue
		}
		ids = append(ids, g.ID)
		access := "Read only"
		if slices.Contains(g.Rights, "write") {
			access = "Player"
		}
		name := g.ID
		if g.Name != "" && g.Name != g.ID && !strings.Contains(g.Name, key) {
			name = g.Name + " (" + g.ID + ")"
		}
		ui.line(strconv.Itoa(len(ids))+".", safeText(name)+" - "+access, 7, false)
	}
	if len(ids) == 0 {
		return nil, errors.New("no games available. Give the key Player access to a game in Afterbaud, then run init again")
	}
	if len(ids) == 1 {
		ui.line("", "Press Enter to choose this game.", 2, false)
	} else {
		ui.line("", "Enter numbers like 1,2 or type all. Game IDs also work.", 2, false)
	}
	for {
		value, err := ui.ask("Games:", false)
		if err != nil {
			return nil, err
		}
		if value == "" && len(ids) == 1 {
			return ids, nil
		}
		if selected, ok := selectGames(ids, value); ok {
			return selected, nil
		}
		ui.line("", "Choose from the list above. Type 1 for the first game.", 2, false)
	}
}

func selectGames(ids []string, value string) ([]string, bool) {
	if strings.EqualFold(value, "all") {
		return ids, true
	}
	var selected []string
	for part := range strings.SplitSeq(value, ",") {
		id := strings.TrimSpace(part)
		if n, err := strconv.Atoi(id); err == nil && n > 0 && n <= len(ids) {
			id = ids[n-1]
		}
		if !slices.Contains(ids, id) {
			return nil, false
		}
		if !slices.Contains(selected, id) {
			selected = append(selected, id)
		}
	}
	return selected, true
}

func safeText(row string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 || r > 126 {
			return '?'
		}
		return r
	}, row)
}
