package deck

import "fmt"

// Changing the guide only changes instructions. The helper still serves
// every game selected in the player's profile.
func gameGuide(games []string, page int) (string, string) {
	if len(games) == 0 {
		return "", ""
	}
	index := page % len(games)
	name := games[index]
	hint := "Press A on the board's Door games menu where offered."
	switch name {
	case "exultimate":
		name, hint = "Exultimate", "Press F2 in graphics mode."
	case "thepit", "thepit-go":
		name, hint = "The PIT!", "Press ? in town or during a monster fight."
	case "lord-native":
		name, hint = "LORD", "Press ! in town, the forest or the inn."
	case "usurper-go":
		name, hint = "Usurper", "Press / on Main Street."
	case "bre-native":
		name, hint = "Barren Realms Elite", "Press ! on the realm menu."
	case "sre":
		name, hint = "Solar Realms Elite", "Press ! in the Galaxy Menu or Government Spending."
	case "tradewars-go":
		name, hint = "Trade Wars", "Press ! at the ship prompt."
	case "the-realms":
		name, hint = "The Realms", "Press ! in the graphical adventure hub."
	case "kitty-planets":
		name, hint = "Kitty Planets", "Use the separate listen command for /ask. See companion help listen."
	}
	if len(games) > 1 {
		name = fmt.Sprintf("%d/%d   %-26s [J] Next game", index+1, len(games), clip(name, 25))
	}
	return name, hint
}

func (d panel) homeFrame(f *frame, style func(int, int) string, row func(int, int, string)) {
	h := d.Home
	f[0] = style(white, 55) + fmt.Sprintf("  PROFILE  /  %-26s  HELPER  /  %-27s", clip(h.Profile, 25), clip(d.Helper.State, 25))
	footer := "[N] New profile   [D] Demo   [Q] Quit"
	if h.Multiple {
		footer = "[B] Next profile   " + footer
	}
	if h.Profile == "" || h.Problem != "" {
		for y := 8; y < 22; y++ {
			row(y, dim, "")
		}
		if h.Profile == "" {
			f[0] = style(white, 55) + fmt.Sprintf("  %-78s", "AFTERBAUD COMPANION   /   GET STARTED")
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
		row(24, white, "[C] Contrast   [Q] Stop helper and quit   [S] Stop and return home")
	case d.Helper.State == "stopped":
		row(23, peach, "[G] Scan games   [T] Test model   [I] Model setup   [C] Contrast")
		row(24, white, footer)
	default:
		row(24, white, "[C] Contrast   [Q] Detach   Helper keeps running.")
		if h.Multiple {
			row(24, white, "[B] Next profile   [C] Contrast   [Q] Detach   Helper keeps running.")
		}
	}
	if d.tab == 0 && d.confirm != "model" {
		game, guide := gameGuide(h.Games, d.page)
		switch d.Helper.State {
		case "stopped":
			row(13, white, "GAME GUIDE     "+game)
			row(15, white, "HINTS MODEL    "+h.Model)
			if h.Model == "" {
				row(15, peach, "HINTS MODEL    Setup needed")
				row(17, mint, "[Enter] Set up your hints model")
			} else {
				row(17, mint, "[Enter] Start helper as Companion")
			}
			if h.Owned {
				row(17, mint, "Starting Companion...")
			}
			row(18, white, "Then invite Companion in your game to ask for private hints.")
			row(19, lilac, guide)
			row(21, dim, "Model calls may incur charges. No calls while idle.")
			if h.ModelProblem != "" {
				row(21, peach, h.ModelProblem)
			}
		case "available":
			row(13, mint, "Invite your helper in the game, then send a private question.")
			if h.Owned {
				row(13, mint, "Invite Companion in the game, then send a private question.")
			}
			row(18, white, "GAME GUIDE     "+game)
			row(19, lilac, guide)
		case "away (reconnecting)":
			row(13, peach, "Reconnecting. Check that your board is running and your key is valid.")
		case "away (budget exhausted)":
			row(13, peach, "No model calls left. Stop and start the helper for a new budget.")
		}
	}
}
