package main

// Keep examples free of credentials. Help is available even when a user's
// settings, board or model cannot be reached.
type page struct {
	syntax, description string
	examples            []string
}

var groups = []struct {
	title string
	names []string
}{
	{"Get started", []string{"demo", "config", "scan", "init", "model"}},
	{"Private questions", []string{"run", "listen", "status", "pause", "resume", "stop"}},
	{"Local notes", []string{"notebook"}},
}

var children = map[string][]string{
	"config":   {"init", "path"},
	"model":    {"show", "check"},
	"notebook": {"prepare", "import", "dial", "export"},
}

var pages = map[string]page{
	"demo": {
		"[-kitty]",
		"Preview sample data offline in an 80 by 24 terminal. This is the default when you start companion without arguments. Keys here only change the preview.",
		[]string{"demo", "demo -kitty"},
	},
	"config": {
		"[init | path]",
		"Show which defaults come from the environment or TOML without printing values. Nonempty environment variables override settings. Saved player and model profiles keep their own endpoints and credential references.",
		[]string{"config init", "config path", "config"},
	},
	"config init": {
		"[--force]",
		"Write a commented template with mode 0600. Edit it privately, then run companion config to check the sources. Existing settings are protected unless you pass --force. This command never copies environment secrets into the template.",
		[]string{"config init", "help config"},
	},
	"config path": {
		"",
		"Print only the settings path, even if the file is missing or malformed. COMPANION_CONFIG selects a file. Otherwise Companion looks for afterbaud-companion/config.toml under XDG_CONFIG_HOME or ~/.config, including on macOS.",
		[]string{"config path"},
	},
	"scan": {
		"[-profile NAME]",
		"Connect to the board and list installation IDs, tool prefixes, grants and capabilities. Discovery opens no console and spends no turns. A missing grant and a worker with no advertised tools are different problems. Check the player key first.",
		[]string{"scan", "scan -profile home"},
	},
	"init": {
		"[-profile NAME] [-headless -games IDS] [options]",
		"Pair a player account on a board that supplies verified identities. Press Enter to use configured defaults. Choose installations from the catalog. The profile pins the board and player, stores only a key reference and cannot overwrite another profile. Use a dedicated Player key and HTTPS outside loopback.",
		[]string{"init", "init -profile home -headless -games exultimate,kitty-planets", "scan -profile home"},
	},
	"model": {
		"show | check [options]",
		"Inspect or test the provider for one task. TOML and environment defaults configure hints. Use a named model profiles JSON file for planning or summaries. A failed route never switches to another provider.",
		[]string{"model show", "model check -task hints", "model show -models models.json -task planning"},
	},
	"model show": {
		"[options]",
		"Inspect the endpoint, model, call budget and fields shared for a task. This works offline and makes no inference request.",
		[]string{"model show", "model show -models models.json -task summaries"},
	},
	"model check": {
		"[options]",
		"Send one potentially billable request with fictional data and the task instructions. The command prints the destination first and checks the response without connecting to the board.",
		[]string{"model check", "model check -models models.json -task planning"},
	},
	"run": {
		"[-profile NAME] [-name NAME] [-models FILE]",
		"Keep this process running on macOS or Linux. A saved profile and version 1 board tools are required. Select the helper in a game and invite it for tips. Waiting costs no calls. Use another terminal for status, pause, resume or stop. Ctrl+C ends the helper.",
		[]string{"run -profile home -name Laptop", "status -profile home", "stop -profile home"},
	},
	"listen": {
		"[-game ID] [-limit N] [options]",
		"Answer private questions in one game in the foreground. In Exultimate press F2 for tips, then Enter and /ask. In Kitty Planets type /ask and use /cancelask to withdraw. A submitted question and visible game details go to the selected model. Idle waits cost no calls. Ctrl+C stops listening.",
		[]string{"listen -limit 5", "listen -profile home -game kitty-planets"},
	},
	"status": {
		"[-profile NAME]",
		"Check a running helper from another terminal as the same OS user. Closing this client leaves the service running. An away helper may have exhausted its model budget.",
		[]string{"status -profile home"},
	},
	"pause": {
		"[-profile NAME]",
		"Cancel active work and release the current invitation. The local process stays alive. Resume it when you are ready to invite the helper again.",
		[]string{"pause -profile home", "status -profile home"},
	},
	"resume": {
		"[-profile NAME]",
		"Reconnect a paused helper. Send a new invitation from the game. Resuming keeps the remaining model budget. Restart the service for a fresh budget.",
		[]string{"resume -profile home"},
	},
	"stop": {
		"[-profile NAME]",
		"Shut down the local helper started with run. Its board entry may remain visible until the lease expires. Use Ctrl+C in the original terminal for a foreground listener.",
		[]string{"stop -profile home"},
	},
	"notebook": {
		"prepare | import | dial | export [options]",
		"Manage private Markdown offline, scoped to a saved board, player, installation and character. Import existing notes before the first prepare. Notebook commands never send notes to a board or model.",
		[]string{"notebook prepare -game pit -character Fir", "help notebook dial"},
	},
	"notebook prepare": {
		"-game ID -character NAME [-profile NAME]",
		"Create a private notebook and roll a persona once, or resume the existing persona. Use the exact same character name on later visits. This does not register a player in the game.",
		[]string{"notebook prepare -game pit -character Fir"},
	},
	"notebook import": {
		"-game ID -character NAME [-profile NAME] < FILE",
		"Read reviewed Markdown from standard input before creating a notebook. Include a Persona section with all five dials. Confirm ownership first and omit credentials and transcripts. Existing notebooks are protected.",
		[]string{"notebook import -game pit -character Fir < THEPIT.md"},
	},
	"notebook export": {
		"-game ID -character NAME -out FILE [-profile NAME]",
		"Write a new owner-only Markdown file. Keep the identity comment for restore under the same board, account, installation and character. Keep exports private.",
		[]string{"notebook export -game pit -character Fir -out Fir.md"},
	},
	"notebook dial": {
		"-game ID -character NAME [options]",
		"Change one persona score. Supply all three change fields. The notebook records the date, old and new values and reason while preserving the first roll.",
		[]string{"notebook dial -game pit -character Fir -dial risk -value 3 -reason Caution"},
	},
}
