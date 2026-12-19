package deck

import "fmt"

func gameGuide(games []string, page int) (string, string) {
	if len(games) == 0 {
		return "", ""
	}
	index := page % len(games)
	name := games[index]
	hint := "Look for Ask a private companion on the board."
	switch name {
	case "exultimate":
		name, hint = "Exultimate", "Press F2 in graphics mode."
	case "thepit", "thepit-go":
		name, hint = "The PIT!", "Press ? in town or during a monster fight."
	case "lord-native":
		name, hint = "LORD", "O then L. Press ! in town, forest or inn."
	case "usurper-go":
		name, hint = "Usurper", "Press / on Main Street."
	case "bre-native":
		name, hint = "Barren Realms Elite", "O then B. Press ! at realm, Operations or Spending."
	case "sre":
		name, hint = "Solar Realms Elite", "Press ! in the Galaxy Menu or Government Spending."
	case "tradewars-go":
		name, hint = "Trade Wars", "Press ! at the ship prompt."
	case "the-realms":
		name, hint = "The Realms", "Press ! in the graphical adventure hub."
	case "kitty-planets":
		name, hint = "Kitty Planets", "Use /ask in the game. Use /cancelask to withdraw."
	}
	return name, hint
}

func (d panel) homeFrame(row func(int, int, string)) {
	h := d.Home
	footer := "[N] New profile   [D] Demo   [Q] Quit"
	if h.Multiple {
		footer = "[B] Next profile   " + footer
	}
	if h.Profile == "" || h.Problem != "" {
		for y := 8; y < 22; y++ {
			row(y, dim, "")
		}
		if h.Profile == "" {
			row(10, rose, "Bring a helper into your game")
			row(12, white, "Connect your board, pick games and choose a model for private hints.")
			row(14, mint, "[Enter] Set up a player profile")
			row(16, lilac, "[D] Try the offline demo with sample games")
			row(20, dim, "You decide when to connect. The helper waits for an in-game invitation.")
		} else {
			row(11, rose, "Cannot open this profile")
			row(13, white, h.Problem)
		}
		row(23, dim, "")
		row(24, white, footer)
		return
	}
	switch {
	case h.Owned:
		row(24, white, "[C] Contrast  [Q] Stop helper and quit  [S] Stop, home")
	case d.Helper.State == "stopped":
		row(23, peach, "[G] Scan games   [T] Test model   [I] Model setup   [C] Contrast")
		if d.width > 0 && d.width < 80 {
			row(23, peach, "[G] Games  [T] Test model  [I] Setup  [C] Contrast")
			footer = "[N] New   [D] Demo   [Q] Quit"
			if h.Multiple {
				footer = "[B] Profile   " + footer
			}
		}
		row(24, white, footer)
	default:
		row(24, white, "[C] Contrast   [Q] Detach   Helper keeps running.")
		if h.Multiple {
			row(24, white, "[B] Next profile   [C] Contrast   [Q] Detach   Helper keeps running.")
		}
	}
	if d.tab == 0 && d.confirm != "model" {
		game, guide := gameGuide(h.Games, d.page)
		if len(h.Games) > 1 {
			game = "all enabled games"
			guide = "[J] Shortcuts   " + guide
		}
		switch d.Helper.State {
		case "stopped":
			if h.Owned {
				row(13, mint, "Connecting to "+game+"...")
				return
			}
			for y := 12; y <= 21; y++ {
				row(y, dim, "")
			}
			row(11, rose, fmt.Sprintf("GAME SHORTCUTS    %d / %d    Up or Down to browse", d.game+1, len(h.Games)))
			start := max(0, d.game-5)
			for i := start; i < min(start+6, len(h.Games)); i++ {
				name, _ := gameGuide(h.Games, i)
				label := fmt.Sprintf("%-26s  %s", clip(name, 26), h.Games[i])
				if i == d.game {
					row(12+i-start, mint, "> "+label)
				} else {
					row(12+i-start, white, "  "+label)
				}
			}
			_, guide = gameGuide(h.Games, d.game)
			row(18, lilac, guide)
			row(19, white, "Model   "+h.Model)
			row(20, mint, "[Enter] Listen for this game")
			if len(h.Games) > 1 {
				row(20, mint, "[Enter] Listen for all games   [L] Highlighted game only")
			}
			row(21, dim, "[A] Ask companion   Questions can share game stats.")
			if len(h.Games) == 0 || h.Model == "" {
				row(20, mint, "[Enter] Set up your model and games")
			}
			if h.ModelProblem != "" {
				row(21, peach, h.ModelProblem)
			}
		case "available":
			if h.Owned {
				row(13, mint, "Listening for "+game)
				row(18, white, "[A] Ask companion   /   Or ask inside your game")
				row(19, lilac, guide)
				row(21, dim, "Waiting for a private question")
				if h.LastReply != nil {
					if last := h.LastReply(); last != "" {
						row(21, mint, last)
					}
				}
			} else {
				row(13, mint, "Listening for private questions")
				row(18, white, "Use Ask companion inside your game.")
				row(19, lilac, "")
				row(21, dim, "")
			}
		case "thinking":
			if h.LastReply != nil {
				row(13, mint, h.LastReply())
			}
		case "away (reconnecting)":
			row(13, peach, "Reconnecting. Check that your board is running and your key is valid.")
		case "away (budget exhausted)":
			row(13, peach, "No model calls left. Stop and start the helper for a new budget.")
		}
	}
}
