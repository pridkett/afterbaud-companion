package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"afterbaud-companion/internal/config"
	"afterbaud-companion/internal/deck"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/service"
	"afterbaud-companion/internal/shift"
	"golang.org/x/term"
)

// Return the terminal to normal line input while running the same commands
// offered by the CLI. Reload profiles and settings when the user returns.
func home(ctx context.Context) error {
	out := output(ctx)
	ui := setupUI{display: out, in: os.Stdin}
	selected := "default"
	// Only try once per configured profile. Stopping or detaching a helper
	// must not trigger a restart when the dashboard refreshes.
	visited := make(map[string]bool)
	for ctx.Err() == nil {
		names, err := profile.Names()
		if err != nil {
			return err
		}
		index := slices.Index(names, selected)
		if index < 0 && len(names) > 0 {
			index, selected = 0, names[0]
		}
		var p profile.Profile
		h := deck.Home{Multiple: len(names) > 1}
		if len(names) > 0 {
			h.Profile = selected
			p, err = profile.Load(selected)
			if err != nil {
				h.Problem = err.Error()
			} else {
				h.Games = p.Games
			}
		}
		router, modelErr := model.Load("")
		if modelErr != nil {
			h.ModelProblem = modelErr.Error()
		} else {
			for _, c := range router.Choices() {
				if c.Active {
					h.Model = c.Model
				}
			}
		}
		var action string
		if !visited[selected] && len(h.Games) > 0 && h.Model != "" && term.IsTerminal(int(os.Stdin.Fd())) {
			visited[selected] = true
			cfg, e := config.Load()
			if e != nil {
				h.ModelProblem = e.Error()
			} else if cfg.AutoListen && inspectHelper(ctx, selected).State == "stopped" {
				action = "start"
			}
		}
		if action == "" {
			action, err = homeScreen(ctx, h, p)
		}
		if err != nil || action == "" {
			return err
		}
		if id, ok := strings.CutPrefix(action, "start:"); ok && slices.Contains(p.Games, id) {
			h.Games = []string{id}
			p.Games = h.Games
			action = "start"
		}
		switch action {
		case "next":
			selected = names[(index+1)%len(names)]
			continue
		case "demo":
			err = deck.Run(false)
		case "new":
			name, e := ui.ask("New profile name [default]:", false)
			if e != nil {
				continue
			}
			if name == "" {
				name = "default"
			}
			if slices.Contains(names, name) {
				selected = name
				continue
			}
			err = setup(ctx, []string{"--profile", name}, os.Stdin, out.Writer)
			if _, e := profile.Load(name); e == nil {
				selected = name
			}
		case "setup":
			err = setup(ctx, []string{"--profile", selected}, os.Stdin, out.Writer)
		case "scan":
			fmt.Fprintln(out, "Checking game access...")
			var board *link.Board
			board, _, err = openBoard(ctx, selected)
			if err == nil {
				h.Catalog = board.GameAccess(shift.Solo)
				board.Close()
				_, err = deck.Dashboard(ctx, selected, false, !out.color, func(context.Context) deck.Player { return deck.Player{Home: &h} })
			}
		case "test":
			err = checkModel(ctx, router, model.Hints)
		case "ask":
			err = ui.askGames(ctx, func(ctx context.Context, text string) (string, error) { return askProfile(ctx, p, router, "", text) })
		case "start":
			var quit bool
			quit, err = runHere(ctx, h, p, router)
			if quit {
				return err
			}
			if err == nil {
				continue
			}
		}
		if ctx.Err() != nil {
			break
		}
		if err != nil {
			fmt.Fprintln(out, out.paint("1;31", "Error"), err)
		} else if action != "test" {
			continue
		}
		if _, err := ui.ask("Press Enter to return to the dashboard.", false); err != nil {
			return nil
		}
	}
	return ctx.Err()
}

func homeScreen(ctx context.Context, h deck.Home, p profile.Profile) (string, error) {
	return deck.Dashboard(ctx, h.Profile, false, !output(ctx).color, func(ctx context.Context) deck.Player {
		var view deck.Player
		if h.Profile != "" && h.Problem == "" {
			view = dashboardView(ctx, h.Profile, p, "")
		}
		view.Home = &h
		return view
	})
}

// The launcher owns only the helper it starts. A separately launched
// controller is inspected and controlled over its usual session socket.
func runHere(ctx context.Context, h deck.Home, p profile.Profile, router *model.Router) (bool, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	h.Owned = true
	var last atomic.Value
	h.LastReply = func() string { v, _ := last.Load().(string); return v }
	questions := make(link.LocalQuestions)
	helper := link.Helper{Profile: p, Name: "Companion", Model: router, Local: questions, OnActivity: func(game, source string) {
		last.Store(time.Now().Format("15:04:05") + "   " + safeText(game) + "   " + source)
	}}
	done := make(chan error, 1)
	go func() {
		done <- service.RunWithModels(ctx, h.Profile, helper.Serve, router)
		stop()
	}()
	ui := setupUI{display: output(ctx), in: os.Stdin}
	var screenErr error
	for {
		var action string
		action, screenErr = homeScreen(ctx, h, p)
		if screenErr != nil || action != "ask" {
			break
		}
		if err := ui.askGames(ctx, questions.Ask); err != nil && ctx.Err() == nil {
			fmt.Fprintln(ui, err)
			_, _ = ui.ask("Press Enter to return to the dashboard.", false)
		}
	}
	stop()
	err := <-done
	if err != nil && !errors.Is(err, context.Canceled) {
		return false, err
	}
	if errors.Is(screenErr, context.Canceled) {
		return false, nil
	}
	return true, screenErr
}
