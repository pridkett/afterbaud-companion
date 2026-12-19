package cli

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
	{"Get started", []string{"demo", "dashboard", "config", "scan", "skill", "init", "model", "version"}},
	{"Play and private questions", []string{"play", "night", "ask", "run", "listen", "status", "pause", "resume", "stop"}},
	{"Notes and feedback", []string{"notebook", "journal", "report", "outbox", "feedback"}},
}

var children = map[string][]string{
	"feedback": {"fetch", "build"},
	"night":    {"preview", "once", "watch", "status", "pause", "resume", "skip"},
	"config":   {"init", "path"},
	"model":    {"show", "check", "compare"},
	"report":   {"preview", "show", "file"},
	"outbox":   {"day", "review", "send", "reconcile", "retry"},
	"notebook": {"prepare", "persona", "import", "dial", "export"},
}

var pages = map[string]page{
	"feedback": {
		"ACTION [options]",
		"Collect cross-player activity in a separate SysOp process. Keep raw reports private and untrusted. Never run with the player environment.",
		[]string{"help feedback fetch", "help feedback build"},
	},
	"feedback build": {
		"-root DIR",
		"Build private daily Markdown from the latest SysOp snapshot offline. Review unclassified feedback privately before the next fetch.",
		[]string{"feedback build -root /srv/feedback"},
	},
	"feedback fetch": {
		"-root DIR [-day YYYY-MM-DD]",
		"Read board activity for missing and partial reports. Supply AFTERBAUD_SYSOP_URL and AFTERBAUD_SYSOP_TOKEN with only @board admin-read. The private snapshot replaces the previous batch. Failed days stay pending. No Markdown is written.",
		[]string{"feedback fetch -root /srv/feedback", "feedback fetch -root /srv/feedback -day 2026-12-02"},
	},
	"night":         {"ACTION [options]", "Run a local Night Shift. Use a JSON list of argument lists, one per game. Check companion help play for job flags. Keep -profile and -models outside the file.", []string{"night preview -plan night.json", "night status"}},
	"night preview": {"-plan FILE [options]", "Review objectives, permissions and price limits offline. Each job needs -deterministic or planning limits. See docs/NIGHT.md for a sample.", []string{"night preview -plan night.json"}},
	"night once":    {"-plan FILE [options]", "Play pending jobs now. The first plan locks this board day. Repeating it never replays a started visit.", []string{"night once -plan night.json"}},
	"night watch":   {"-plan FILE -at HH:MM -zone ZONE [options]", "Keep this process running to play daily. Catch up only on the current local date. Ctrl+C ends the watcher.", []string{"night watch -plan night.json -at 03:15 -zone America/New_York"}},
	"night status":  {"[options]", "Show the latest local run, pending jobs, checkout status, model usage and remaining turns when known.", []string{"night status"}},
	"night pause":   {"[options]", "Pause before the next authorized action. Check status until the current seat has closed. This persists across restarts.", []string{"night pause"}},
	"night resume":  {"[options]", "Clear a pause after reviewing the game, journal and reports. Use night once for remaining jobs or restart watch for future dates. Interrupted games stay stopped.", []string{"night resume", "night once -plan night.json"}},
	"night skip":    {"[-game ID] [options]", "Skip a pending job for this board day. Pause first to prevent a race with entry.", []string{"night skip -game thepit"}},
	"play": {
		"GAME [options] | --all [options] | [-game ID] -character NAME [options]",
		"Play GAME or --all to spend daily turns on existing characters in profile order. This files reports automatically and can buy one BRE agricultural region per year. Use --file=false or --buy-region=false to opt out. Use --style for a temporary strategy. Daily play uses your setup model and character story by default. Calls may incur charges. Use --deterministic to play locally or --share-persona=false to omit the story. For one objective use the -character form. For exultimate, use a dedicated marked account and -create because entry can register a character. For kitty-planets, survey an existing captain or use -hold-ship to draft one hold without submitting. For the-realms, use the full ruler ID to explore one safe hex. For tradewars-go, authorize one route with -trade, -ship and -to. Add -sell-at for a second port. For sre, specify -galaxy and the exact empire name. A positive -food-planet-credits cap allows one food planet during saved phase 11. In bre-native, play one economic year with an existing realm. Use -buy-region only for a new year or -resume to finish spending without purchasing. Use your exact character name to play one PIT! trainee bout, LORD forest search or Usurper solo dungeon encounter. Defeat can cost gold. The PIT! deposits pocket gold when possible and counts retreat as a loss. Usurper retreat can fail and cost HP. With -create, Usurper registers a female Troll Barbarian if needed. Register in LORD yourself. Choose -deterministic or supply a planning route and -call-micros. Use -file for report delivery.",
		[]string{"play BRE", "play --all --style cautious", "play --character Example --deterministic --file",
			"play -game exultimate -character Lantern -create -turns 32 -duration 2m -deterministic",
			"play -game kitty-planets -character Pilot -hold-ship 1 -deterministic",
			"play -game the-realms -character ruler:EXACT_ID -turns 24 -deterministic",
			"play -game tradewars-go -character Scout -ship Pioneer -trade -to 124 -turns 12 -deterministic",
			"play -game sre -galaxy Renegade -character Testonia -deterministic",
			"play -profile home -game bre-native -character Example -deterministic -buy-region",
			"play -profile home -game thepit -character Traveller -deterministic",
			"play -profile home -game lord-native -character Traveller -deterministic",
			"play -profile home -game usurper-go -character Traveller -deterministic"},
	},
	"dashboard": {
		"[-profile NAME] [-id ID] [-kitty] [-contrast]",
		"Attach to a player profile in an 80 by 24 terminal. Read local Night Shift and report status even with the helper stopped. Controls affect companion run only.",
		[]string{"dashboard", "dashboard -profile home -kitty"},
	},
	"version": {
		"",
		"Print the release label, Git commit, target system and Go version offline. Local unstamped builds show dev and unknown.",
		[]string{"version", "--version"},
	},
	"demo": {
		"[-kitty]",
		"Preview sample data offline in an 80 by 24 terminal. Keys here only change the preview. Run companion without arguments for your player dashboard.",
		[]string{"demo", "demo -kitty"},
	},
	"config": {
		"[init | path]",
		"Show the dashboard listening preference and where board and model settings come from without printing credentials. Nonempty environment variables override settings. Saved player and model profiles keep their own endpoints and credential references.",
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
	"skill": {"[-game ID] [-profile NAME]", "Print the game’s private advice guide and available reads without calling the model or looking up player data.", []string{"skill -game bre-native"}},
	"scan": {
		"[-profile NAME]",
		"List grants and support for advice, solo play, sharing and reporting. Use the installation ID with -game, even when the adapter has another name. Terminal-only entries are informational. Discovery opens no console and spends no turns.",
		[]string{"scan", "scan -profile home"},
	},
	"init": {
		"[-profile NAME] [-headless -games IDS] [options]",
		"Press Enter for a local board or enter its HTTPS /mcp address. Paste a player key at the hidden prompt or press Enter to use a configured key. Pick games by number or type all. Choose Ollama, LM Studio, OpenAI, Anthropic or a proxy. For a proxy enter its base URL and select Chat Completions, Responses or Messages. Enter a model ID and paste a separate API key if needed. Keys are saved in private plaintext TOML. Press Enter at the LLM menu to skip or keep your settings. Run init again with the same profile to change the shared model.",
		[]string{"init --profile home", "init -profile home -headless -games exultimate,kitty-planets", "model show"},
	},
	"model": {
		"show | check | compare [options]",
		"Inspect or test the provider for one task. Setup, TOML and environment defaults configure hints and planning. Use a named model profiles JSON file for separate providers or summaries. A failed route never switches to another provider.",
		[]string{"model show", "model check -task hints", "model show -models models.json -task planning"},
	},
	"model show": {
		"[options]",
		"Inspect the endpoint, model, call budget and fields shared for a task. This works offline and makes no inference request.",
		[]string{"model show", "model show -models models.json -task summaries"},
	},
	"model compare": {
		"[-live -models FILE]",
		"Replay fictional hints, planning and summaries offline on all three APIs. With -live, measure the three routes in the supplied file. Compare elapsed time, token counts, estimated cost and a simple expected-answer check. No board connection.",
		[]string{"model compare", "model compare -live -models models.json"},
	},
	"model check": {
		"[options]",
		"Send one potentially billable request with fictional data and the task instructions. See the exact POST URL, model and API. On failure, check the HTTP status and provider message. Use model show for offline details.",
		[]string{"model check", "model check -models models.json -task planning"},
	},
	"ask": {
		"[--game ID] [--profile NAME] [--models FILE] [QUESTION]",
		"Ask about your enabled games. Omit the question to type it privately or read it from stdin. Your hints model can see enabled game IDs and request guides and read-only game reports. Use --game to restrict the scope. No turns are played.",
		[]string{"ask \"Where do I have turns left?\"", "ask --game bre-native"},
	},
	"run": {
		"[-profile NAME] [-name NAME] [-models FILE] [--game ID]",
		"Listen across all enabled games, or use --game to restrict the helper. Keep this process running on macOS or Linux. A saved profile and version 1 board tools are required. Use ! in native BRE or LORD. For the default board catalog use O, 1, A. Strategy prompts can include player stats. Waiting costs no calls. Use another terminal for status, pause, resume or stop. Ctrl+C ends the helper.",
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
		"prepare | persona | import | dial | export [options]",
		"Manage private Markdown offline, scoped to a saved board, player, installation and character. Import existing notes before the first prepare. Notebook commands never send notes to a board or model.",
		[]string{"notebook prepare -game pit -character Fir", "help notebook dial"},
	},
	"notebook persona": {
		"[-game ID] -character NAME [-from FILE [-reason TEXT] | -out FILE]",
		"Show or create the active character profile offline. Merge a complete or partial TOML file with --from. Keep using the exact in-game name. Priority, habit, lucky number and dials guide daily play. The original roll and game notes stay in the notebook.",
		[]string{"notebook persona --game bre-native --character Example", "notebook persona --game bre-native --character Example --from ruler.toml"},
	},
	"notebook prepare": {
		"[-game ID] -character NAME [-profile NAME]",
		"Create a private notebook and roll a persona once, or resume the existing persona. Use the exact same character name on later visits. This does not register a player in the game.",
		[]string{"notebook prepare -game pit -character Fir"},
	},
	"notebook import": {
		"[-game ID] -character NAME [-profile NAME] < FILE",
		"Read reviewed Markdown from standard input before creating a notebook. Include a Persona section with all five dials. Confirm ownership first and omit credentials and transcripts. Existing notebooks are protected.",
		[]string{"notebook import -game pit -character Fir < THEPIT.md"},
	},
	"notebook export": {
		"[-game ID] -character NAME -out FILE [-profile NAME]",
		"Write a new owner-only Markdown file. Keep the identity comment for restore under the same board, account, installation and character. Keep exports private.",
		[]string{"notebook export -game pit -character Fir -out Fir.md"},
	},
	"notebook dial": {
		"[-game ID] -character NAME [options]",
		"Change one persona score. Supply all three change fields. The notebook records the date, old and new values and reason while preserving the first roll.",
		[]string{"notebook dial -game pit -character Fir -dial risk -value 3 -reason Caution"},
	},

	"journal": {
		"[-game ID] -character NAME [-profile NAME]",
		"Review recent receipts offline after the writer exits. A pending action might already have taken effect. Check game activity before continuing. This command never retries or clears pending work.",
		[]string{"journal -profile home -game pit -character Fir"},
	},
	"report": {
		"preview | show | file [options]",
		"Prepare a private checkout offline. Use one local ID per visit. Review the JSON before approving it. Only outbox commands can send an approved report to the board.",
		[]string{"report preview -id visit-01 < visit.json", "report show -id visit-01"},
	},
	"report preview": {
		"-id ID [options] < FILE",
		"Save one visit from standard input and print a JSON preview. Supply a UTF-8 JSON object up to 4 MiB with game and status (finished, paused or blocked). Include the board day when known. Omit credentials and private transcripts.",
		[]string{"report preview -id visit-01 -remaining 2 < visit.json"},
	},
	"report show": {
		"-id ID [options]",
		"Read the original evidence and local approval policy. Check each part and the number pending before approving the visit.",
		[]string{"report show -id visit-01"},
	},
	"report file": {
		"-id ID [options]",
		"Authorize every part of the visit for later delivery. This only records local approval, including parts outside the preview allowance. Use outbox send separately to submit.",
		[]string{"report file -id visit-01"},
	},
	"outbox": {
		"day | review | send | reconcile | retry [options]",
		"Track delivery of approved checkouts. Read the board day before play. After play, close your seat and review the report. Only send and retry can submit parts to the board.",
		[]string{"outbox day -game thepit-go", "outbox review -id visit-01"},
	},
	"outbox day": {
		"[-game ID] [-profile NAME]",
		"Read the board date for an enabled game. Record this date as the day in your visit JSON.",
		[]string{"outbox day -game thepit-go"},
	},
	"outbox review": {
		"-id ID [-profile NAME]",
		"Inspect saved delivery status offline. The JSON shows the board day, confirmed parts, total parts and any hold.",
		[]string{"outbox review -id visit-01"},
	},
	"outbox send": {
		"-id ID [-profile NAME]",
		"Submit approved parts to the board. Close your game seat first. The board must confirm the original day and Player write access. If a receipt is missing, use reconcile before considering retry.",
		[]string{"outbox send -id visit-01"},
	},
	"outbox reconcile": {
		"-id ID [-profile NAME]",
		"Check board activity for missing receipts without submitting a report. Ambiguous matches stay pending. Review the result before deciding whether to retry.",
		[]string{"outbox reconcile -id visit-01"},
	},
	"outbox retry": {
		"-id ID [-profile NAME]",
		"Check again and resend an absent part on the original day. This can also submit remaining approved parts. Wait for outstanding requests to settle and review the evidence to avoid duplicate delivery.",
		[]string{"outbox retry -id visit-01"},
	},
}
