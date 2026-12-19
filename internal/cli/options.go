package cli

import (
	"flag"
	"strings"

	"afterbaud-companion/internal/report"
	"afterbaud-companion/internal/shift"
)

// Each invocation and each help page gets a fresh set, so help always uses
// the parser's own flag names, descriptions and defaults.
type options struct {
	*flag.FlagSet
	all, sharePersona                                                 bool
	style, from                                                       string
	profile, models, task, game, character, galaxy, out, dial, reason string
	plan, at, zone                                                    string
	url, keyRef, games, name, id, root, day                           string
	value, limit, remaining                                           int
	kitty, contrast, headless, force, live                            bool
}

func optionsFor(topic string) *options {
	if topic == "play" {
		return playOptions(new(shift.Options))
	}
	o := &options{FlagSet: flag.NewFlagSet(topic, flag.ContinueOnError)}
	cmd, action, _ := strings.Cut(topic, " ")
	switch cmd {
	case "init":
		o.StringVar(&o.profile, "profile", "", "Choose a profile `name`. First setup creates default. For a paired profile, go directly to LLM setup.")
	case "ask", "scan", "listen", "skill", "dashboard", "night", "run", "status", "pause", "resume", "stop", "notebook", "journal", "report", "outbox":
		o.playerFlags()
	}
	if cmd == "ask" || cmd == "listen" || cmd == "run" || cmd == "model" {
		o.StringVar(&o.models, "models", "", "Model profiles JSON `file`. Overrides COMPANION_MODELS and the setup model.")
	}
	switch cmd {
	case "feedback":
		if action == "fetch" || action == "build" {
			o.StringVar(&o.root, "root", "", "Absolute private SysOp `directory` for one board. Required.")
		}
		if action == "fetch" {
			o.StringVar(&o.day, "day", "", "Refresh a single `date` (YYYY-MM-DD) within 30 board dates.")
		}
	case "night":
		switch action {
		case "preview", "once", "watch":
			o.StringVar(&o.plan, "plan", "", "JSON `file` with one array of play arguments per game.")
			o.StringVar(&o.models, "models", "", "Planning profiles JSON `file`. Overrides COMPANION_MODELS.")
			if action == "watch" {
				o.StringVar(&o.at, "at", "", "Daily local `HH:MM` in 24-hour time.")
				o.StringVar(&o.zone, "zone", "", "IANA time `zone` such as America/New_York.")
			}
		case "skip":
			o.StringVar(&o.game, "game", "", "Queued or busy game `ID`.")
		}
	case "dashboard":
		o.BoolVar(&o.contrast, "contrast", false, "Use high contrast for text and controls.")
		o.StringVar(&o.id, "id", "", "Include a local visit `ID` alongside Night Shift checkouts.")
		fallthrough
	case "demo":
		o.BoolVar(&o.kitty, "kitty", false, "Use the pixel banner in a Kitty graphics terminal.")
	case "config":
		if action == "init" {
			o.BoolVar(&o.force, "force", false, "Replace existing settings, including saved keys, with a blank template.")
		}
	case "init":
		o.BoolVar(&o.headless, "headless", false, "Pair the board only, without prompts. Supply -games and configure a board and key first.")
		o.StringVar(&o.games, "games", "", "Installation `IDs` from scan, separated by commas.")
		o.StringVar(&o.url, "url", "", "Board /mcp `URL`. Overrides AFTERBAUD_MCP_URL and board.url.")
		o.StringVar(&o.keyRef, "key-ref", "", "Skip the paste prompt with a saved `reference` such as config:board, env:NAME or keychain:NAME.")
	case "model":
		if action == "compare" {
			o.BoolVar(&o.live, "live", false, "Send one potentially billable fictional request for each task. Requires -models.")
			break
		}
		o.StringVar(&o.task, "task", "hints", "Choose a `task` from hints, planning or summaries.")
	case "skill":
		o.StringVar(&o.game, "game", "", "Installation `ID` with a game guide.")
	case "listen":
		o.StringVar(&o.game, "game", "", "Installation `ID` with listen support from scan.")
		o.IntVar(&o.limit, "limit", 0, "Cap model calls at `N` for this launch. A smaller profile budget still applies.")
	case "ask", "run":
		o.StringVar(&o.game, "game", "", "Restrict this invocation to one enabled installation ID. Defaults to all enabled games.")
		if cmd == "ask" {
			break
		}
		o.StringVar(&o.name, "name", "Companion", "Helper `name` shown in the game, 1 to 48 printable bytes.")
	case "report", "outbox":
		if action == "day" {
			o.StringVar(&o.game, "game", "", "Enabled installation `ID`.")
		} else if cmd == "report" || action != "" {
			o.StringVar(&o.id, "id", "", "Local visit `ID`. Use the same ID for every step.")
		}
		if cmd == "report" {
			o.IntVar(&o.remaining, "remaining", report.DailyLimit, "Preview up to `N` parts within today's quota. Approval covers the whole visit.")
		}
	case "notebook", "journal":
		o.StringVar(&o.game, "game", "", "Enabled installation `ID` from scan.")
		o.StringVar(&o.galaxy, "galaxy", "", "Exact galaxy for SRE visits.")
		o.StringVar(&o.character, "character", "", "Exact in-game `name`. Required.")
		switch action {
		case "persona":
			o.StringVar(&o.from, "from", "", "Merge persona TOML from a `file` or - for standard input.")
			o.StringVar(&o.out, "out", "", "Write the active persona to a new private TOML `file`.")
			o.StringVar(&o.reason, "reason", "", "Short explanation of this character change.")
		case "export":
			o.StringVar(&o.out, "out", "", "New private Markdown `file`. Required.")
		case "dial":
			o.StringVar(&o.dial, "dial", "", "Choose a `dial` from aggression, risk, greed, loyalty or chattiness.")
			o.IntVar(&o.value, "value", 0, "New score `N` from 1 to 10.")
			o.StringVar(&o.reason, "reason", "", "Brief `text` explaining the change. Keep sensitive details out of shell history.")
		}
	}
	return o
}
