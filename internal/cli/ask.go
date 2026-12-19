package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/profile"
	"golang.org/x/term"
)

func init() {
	register("ask", "Ask about one game or compare your enabled games", askCommand)
}

func askCommand(ctx context.Context, args []string) error {
	flags := optionsFor("ask")
	if err := flags.parse(ctx, args); err != nil {
		return err
	}
	p, err := profile.Load(flags.profile)
	if err != nil {
		return err
	}
	r, err := model.Load(flags.models)
	if err != nil {
		return err
	}
	if flags.NArg() > 1 {
		return errors.New("put options before a single quoted question")
	}
	text := strings.TrimSpace(flags.Arg(0))
	if text == "" {
		ui := setupUI{display: output(ctx), in: os.Stdin, scanner: bufio.NewScanner(os.Stdin)}
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			if ui.scanner.Scan() {
				text = ui.scanner.Text()
			}
		} else if ui.interactive && !flags.headless {
			text, err = ui.ask("Question:", false)
			if err != nil {
				return err
			}
		}
	}
	if strings.TrimSpace(text) == "" {
		return errors.New("supply a question after the options")
	}
	answer, err := askProfile(ctx, p, r, flags.game, text)
	if err != nil {
		return err
	}
	fmt.Fprintln(output(ctx), answer)
	return nil
}

func askProfile(ctx context.Context, p profile.Profile, r *model.Router, game, text string) (string, error) {
	b, err := link.ConnectProfile(ctx, p)
	if err != nil {
		return "", err
	}
	defer b.Close()
	return b.Ask(ctx, r, game, text)
}

func (ui setupUI) askGames(ctx context.Context, ask func(context.Context, string) (string, error)) error {
	ui.line("", "Your hints model can request guides and read-only reports for enabled games. Calls may cost money.", 2, false)
	text, err := ui.ask("Question (Enter to cancel):", false)
	if err != nil || text == "" {
		return err
	}
	answer, err := ask(ctx, text)
	if err != nil {
		return err
	}
	fmt.Fprintln(ui, answer)
	_, err = ui.ask("Press Enter to return to the dashboard.", false)
	return err
}
