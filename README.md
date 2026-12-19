# Afterbaud Companion

A player-run Go program for getting help inside a door game, delegating a shift of play and sending useful feedback to the board.

[Install or build locally](docs/RELEASE.md) · [Games and controls](docs/GAMES.md) · [Product design and rollout](docs/DESIGN.md) · [Board and game protocol](docs/PROTOCOL.md) · [Checks and limitations](docs/CHECKS.md)

Run `./afterbaud-companion` after `go build`, or `companion` if installed.
Once you set up a profile, games and a hints model, Companion automatically
listens across enabled games whenever you open it. Leave the dashboard open
when you switch games. Press **A** to [ask a question across games](#ask-across-games)
or **S** then **Y** to stop listening.

![Player dashboard listening for all enabled games](docs/home.png)

| Command | What works here |
| --- | --- |
| `companion` | Open the [player dashboard](docs/DASHBOARD.md), set up a profile and start your helper in this terminal. |
| `companion version` | Show the release label, commit, target and Go version offline. |
| `companion dashboard` | [Attach to the player dashboard](docs/DASHBOARD.md) for helper controls, Night Shift and checkouts. |
| `companion demo` | Offline, interactive 256-color ANSI preview with sample data. Add `-kitty` for the pixel-art banner. |
| `companion config` | Show setting sources. Use `config init` to create a private TOML template and `config path` to locate it. |
| `companion init` | Pair a board, pick games and optionally set up an LLM for hints. |
| `companion scan` | Live, read-only discovery of authorized targets, prefixes, grants and selected tool families on Afterbaud. |
| `companion model show`, `model compare`, `model check` | Inspect a route or compare fictional examples offline. Use `check` for one synthetic request. |
| `companion play BRE`, `companion play --all` | [Play daily turns](docs/PLAYTEST.md) with a persistent personality and report each visit to Afterbaud. |
| `companion play --game ID --character NAME` | Play [The PIT!](docs/PLAY.md), [LORD](docs/LORD.md), [Usurper](docs/USURPER.md), [BRE](docs/BRE.md), [SRE](docs/SRE.md), [Trade Wars](docs/TRADEWARS.md), [The Realms](docs/REALMS.md), [Kitty Planets](docs/PLANETS.md) or [headless Exultimate](docs/HEADLESS.md) with a turn budget, private notes and optional checkout delivery. |
| `companion night` | [Preview and schedule game visits](docs/NIGHT.md), run once, pause, skip or review the latest board day. |
| `companion skill [-game ID]` | Show the installed [game guide and eligible advice tools](docs/ADAPTERS.md#publishing-a-game-skill). |
| `companion ask` | Ask about your enabled games, or use `--game ID` to restrict the question. |
| `companion run` | Serve private questions across a saved profile's games on boards with version 1 companion tools. |
| `companion status`, `pause`, `resume`, `stop` | Inspect and control the service locally. |
| `companion report`, `companion outbox` | [Preview, approve, send and reconcile player checkouts](docs/REPORT.md). |
| `companion feedback fetch`, `feedback build` | [Collect board activity](docs/FEEDBACK.md) with a dedicated read-only SysOp key and build private daily Markdown offline. |
| `companion journal` | Review [recent receipts and pending game actions](docs/JOURNAL.md) offline. |
| `companion listen` | A foreground, tips-only listener for Exultimate or Kitty Planets. It waits for a submitted question, asks a configured model and delivers the answer privately. |

[Delegate a walk or pickup](docs/DELEGATION.md) using F3 in a compatible Exultimate game.

For an independently running helper, use `companion dashboard -profile home` in a second terminal while `companion run -profile home` is running. The demo has no network access. It cannot disconnect a separately running listener.

## Build and run

With Go 1.26.5 or later, run these commands from the repository root.

```sh
go build
./afterbaud-companion
```

To use the `./bin/companion` path shown in the examples, run
`go build -o bin/companion` instead.

## Explore the CLI

Use `companion --help` for a command index. After a plain `go build`,
use `./afterbaud-companion` in place of `companion`.

```sh
companion help start
companion help environment
companion help config
companion model check --help
companion help notebook dial
companion help all | less
```

Use `companion help COMMAND [ACTION]` or append `-h` or `--help` to a command
or action. Help works offline, even before configuration. Each page explains
the command, its options and examples. `help start` walks through pairing a
helper. `help environment` lists overrides. `help all` prints the full manual.

CLI colors are automatic on terminals. Pipes, redirected output, `TERM=dumb`
and a nonempty `NO_COLOR` use plain text. Put `--color=auto|always|never` or
`--no-color` before the command to override this behavior. For example, try
`companion --color=always help all | less -R`. The path from `config path`
always stays plain. The interactive demo uses its own terminal graphics.

## Try the interface

Use an 80 × 24 or larger UTF-8 terminal.

```sh
./afterbaud-companion demo -kitty
```

Omit `-kitty` for ANSI. Press **1**, **2**, **3** or **Tab** to switch screens, **Space** to advance a sample scenario, **M** to preview model labels, **X** to simulate disconnect and **Q** to quit.

## Try a board

Create a player key in Afterbaud under **P → 5 → A**. Select only the games you want. Use a dedicated key with Player access to the selected game for tips. Keep board administration and inbox access off.

### Set up a board and a model for hints and daily play

```sh
./bin/companion init --profile home
```

1. Press Enter for `http://localhost:8080/mcp` or enter your board URL.
2. Paste the player key at the hidden prompt. If you already configured a
   key, press Enter to use it.
3. Choose games by number, such as `1,2`, or type `all`.
4. Choose Ollama, LM Studio, OpenAI, Anthropic or a proxy. For a proxy,
   enter just the server address (for example `https://proxy.example.org`)
   and choose Chat Completions, Responses or Messages. Companion shows
   the full POST URL before you save.
   Enter the model ID and paste a separate API key if needed. For example,
   choose **1** for Ollama, enter a name from `ollama list` and press Enter
   at the key prompt for a keyless server. Press Enter at the provider menu
   to skip this step or keep the current settings.

Run `./bin/companion init --profile home` again to return to the model menu. The
model is shared across profiles. Choosing a provider replaces the model
settings in `config.toml`, including any saved model key. Setup makes no
inference requests. Use `./bin/companion model show` to inspect the settings or
`./bin/companion model check`
to send one fictional question that may incur a charge.

Run `./bin/companion scan --profile home` to check access. A pasted key is
saved after setup in `~/.config/afterbaud-companion/keys/home.toml` (or under
`XDG_CONFIG_HOME`). The file is plaintext, mode `0600`, and tied to the board
URL. Change its `token` to rotate the key.

### Configure defaults in a file

To edit settings by hand, use the following commands. Skip the first one if
the file already exists.

```sh
./bin/companion config init
"$EDITOR" "$(./bin/companion config path)"
```

Companion reads `~/.config/afterbaud-companion/config.toml`, including on macOS.
Set `XDG_CONFIG_HOME` to change the root in place of `~/.config`, or set
`COMPANION_CONFIG` to a specific file. A missing default file is fine.
An explicitly selected file must exist. Only `config init --force` replaces
existing settings with a fresh template.

```toml
[dashboard]
auto_listen = true

[board]
url = "http://127.0.0.1:8080/mcp"
token = "replace-with-your-player-key"

[model]
url = "http://127.0.0.1:8081"
api = "chat"  # or "responses" or "messages"
name = "your-installed-model-id"
# key = "replace-with-your-model-key"  # omit for keyless inference
```

Set `auto_listen = false` under `[dashboard]` to wait for **Enter** on
launch. This preference only affects the interactive launcher. The explicit
`run` command always starts the helper and `dashboard` only attaches.

The model section is optional for discovery. Run `./bin/companion config` to
check the listening preference and setting sources without printing credentials, then run
`./bin/companion scan`.

**Credentials are plaintext.** The template is created with mode `0600` in
a directory created with mode `0700`. To store secrets separately, replace
`token` with `token_file = "board.token"` or `key` with `key_file = "model.key"`.
Use one line per credential file. Relative paths start beside the TOML file
and `~/` starts in your home directory. Keep all three files private
(`chmod 600`). Companion rejects symlinks and group or world access.
Use a different key for each service.

Nonempty environment variables override individual settings. You can also
skip the file entirely. For example, load `AFTERBAUD_MCP_TOKEN` privately from
your secret manager, then run

```sh
export AFTERBAUD_MCP_URL='http://127.0.0.1:8080/mcp'
./bin/companion scan
```

If you change a URL supplied in TOML, provide the corresponding credential
for the new URL. Companion refuses to forward the file's credential to a
different endpoint.

HTTP is allowed only on loopback. Use HTTPS for a remote board. Keep credentials out of URLs, shell arguments and profile files. The scanner calls only `afterbaud_get_permissions`, `afterbaud_list_games` and paginated `tools/list` after connecting. A granted installation with no advertised tools may have an unavailable worker. A missing installation may have lost its grant. Discovery never opens a console or plays a turn.

Read [Custom and legacy games](docs/ADAPTERS.md) for the advice, solo play,
sharing and reporting indicators. Use the scanned installation ID even
when the adapter name differs. With an available helper, choose **O → 1 → A** in
the default graphical menu to ask a private question
without launching a game. Terminal-only entries are for display.

The helper gives its model [read-only MCP tools](docs/MODELS.md#private-questions-and-mcp-tools)
when the game supports them. For example, in [BRE](docs/BRE.md) the model
can check saved gold and bank deposits before answering a money question.
Each model round counts toward your call budget. Games publish their
own instructions and read-only tools through `companion_skill`. After
updating the worker, reconnect and try
`companion skill -profile home -game bre-native` to inspect the guide.

### Player profiles

Run `./bin/companion init` for guided setup. Press Enter to use your configured defaults and select one or more installation IDs from the catalog. For unattended setup with the same defaults, run

```sh
./bin/companion init -headless -profile home -games exultimate
./bin/companion scan -profile home
```

When the TOML file supplies a token, setup saves only the reference `config:board`. Otherwise the default is `env:AFTERBAUD_MCP_TOKEN`. Existing profiles keep their own endpoints and credential references.

Use `-url` to override the board endpoint at setup. Separate installation IDs with commas. To use an existing credential store entry, pass `-key-ref keychain:home`. Use service `afterbaud-companion` and account `home` for the generic password in macOS Keychain or the matching service and account attributes in Linux Secret Service (`secret-tool`). Choose a different account name for each key. Names starting with `COMPANION_MODEL_KEY` are reserved for models.

Profiles live in `afterbaud-companion/board-NAME.json` under your OS user configuration directory. The private file stores the endpoint, opaque board and account IDs, enabled installations and credential reference. Rotate the key at its source. Every connection verifies both IDs and current grants. Player mode refuses SysOp and administrator keys. Choose a new name to change the selection or pair another account. Existing names cannot be overwritten.

### Choosing a profile and game

The CLI selects a single saved profile automatically, regardless of its name.
Commands that need one game also select it when there is only one choice.
With several choices, enter a number or name at the prompt. Use
`--profile NAME` or `--game ID` to skip the corresponding prompt. With
`--headless` or redirected input or output, supply each ambiguous choice
explicitly, even when one profile is called `default`.

`play` uses the profile's enabled installations. Check `companion scan` for
solo support. `listen` and `skill` offer games with compatible tools.
`run` and `ask` default to the profile's readable games. Pass `--game ID`
to restrict either command to one installation. With no saved profiles,
`scan`, `listen` and `skill` can use environment or TOML settings.
These temporary connections cannot verify a previous identity.

### Autonomous playtesting

Use an existing character to play today's turns or visit all enabled games
in profile order. Both commands spend real turns and file reports automatically.

```sh
afterbaud-companion play BRE
afterbaud-companion play --all
```

Both commands use the model saved during setup. It receives the game guide,
legal choices and the current character's [personality and play strategy](docs/NOTEBOOK.md#create-a-character-profile).
Model calls may incur charges. The default limit is 32 calls across the run
with no currency cap. Use `--share-persona=false` to omit the story or
`--deterministic` for local play. Local play is automatic without a model.
Afterbaud reports exclude the personality and story.

Use `companion notebook persona --game bre-native --character Example` to see
the current profile or create one. Try `--style cautious`, `bold` or
`merchant` for one run. BRE can buy one agricultural region per year. Use
`--buy-region=false` to skip purchases and `--file=false` to keep reports local.
See [daily playtesting](docs/PLAYTEST.md) for game coverage, limits, model
planning and how Afterbaud uses feedback.

### Playing and reporting one objective

To play one real [BRE economic year](docs/BRE.md) and report the result,
replace Example with your existing realm name. If BRE is your only enabled
game, you can omit `--game bre-native`. This command spends a turn
and allows normal upkeep.

```sh
companion play --game bre-native --character Example --deterministic --file
```

Without `--file`, the checkout stays local. With it, Companion submits the
visit status, remaining turns when known and recognized problems after
the session closes with no unresolved action. Look for **checkout verified**.
If delivery fails, use the [outbox](docs/REPORT.md) to check the receipt
before retrying delivery. Repeating `play` can spend another turn.

Use [Night Shift](docs/NIGHT.md) for scheduled visits across games.
Each adapter has a specific objective. The [SysOp feedback tools](docs/FEEDBACK.md)
group reported problems into daily files for review. Changes to games or
adapters still need a separate review and implementation.

### Model selection

Use [named model profiles](docs/MODELS.md) to route hints, planning and
summaries independently. Profiles support compatible Chat Completions,
Anthropic Messages and OpenAI Responses. Run `companion model compare` for
an offline replay with fictional prompts, usage and prices.
Run `companion model show -models models.json` to
inspect the hints route offline or `companion model check -models models.json`
to test it with one fictional question. Use the same `-models` file with
`run` or `listen`, or set `COMPANION_MODELS`. With neither option, both commands
use the model settings above. The exports below are optional if you filled
in `[model]`.

### Ask across games

Press **A** in the main dashboard or run a one-off question from a terminal.

```sh
afterbaud-companion ask "Which games have turns left?"
afterbaud-companion ask "How much gold do I have in BRE?"
afterbaud-companion ask --game lord-native "How many forest fights do I have?"
```

Omit the question to type it without putting it in shell history. A general
question shares enabled game IDs with your hints model. It can compare saved
counters, load game guides and request approved reports. It can also check
today’s and yesterday’s play and checkout status when available.
Counters depend on the installed workers. Asking never plays a turn.
In-game questions stay scoped to the installation that sent them.

### Keep a helper available

To keep your helper running after you close the dashboard, start the helper
separately. This example uses a [named model profile](docs/MODELS.md).
Omit `-models models.json` to use the model you set up in the dashboard.

```sh
./bin/companion run -profile home -name Laptop -models models.json
```

Select **Laptop** in a participating game and explicitly invite it for tips.
A submitted question goes to the configured model with visible context
such as the panel, live counters, object names, verbs and relative coordinates. It
also receives the game guide and eligible tool definitions. The model
can request [specific reports](docs/GAMES.md#game-data-for-private-questions)
such as saved balances or carried items.
Exultimate also supports a separately approved [F3 action](docs/DELEGATION.md).
The helper cannot open a console or close a player's seat. Waiting makes no
model calls. The name is visible to your account on the board.

Use another terminal under the same OS user to run these commands as needed.

```sh
./bin/companion status -profile home
./bin/companion pause -profile home
./bin/companion resume -profile home
./bin/companion stop -profile home
```

- Closing a status client leaves the service running. A private Unix socket
  and a lock keep one controller per profile, including foreground listeners.
- Pause cancels work and leaves the lease. Resume reconnects with the
  remaining model budget. The service retries lost connections with jittered
  backoff up to 30 seconds and respects longer board Retry-After delays.
  Invite the helper again after a resume, reconnect or restart.
- Exhausting the hints budget sets the helper to **away**. It stays online
  so the game can collect the last answer. Restart to begin a new budget.
- Stop, Ctrl+C or SIGTERM ends the service and releases its lease. A lost
  connection or rate limit may leave the old entry visible until it expires.
  The service never replays a reply after losing its receipt.

### Foreground questions on older boards

Start Exultimate in the graphical game with the **same regular player account**. Press **F2** for tips. With the current board contract the first matching Player grant to observe the seat binds to it. Use one listening client. Start the listener in another terminal.

```sh
export COMPANION_MODEL_URL='http://127.0.0.1:8081'
export COMPANION_MODEL_API='chat'
export COMPANION_MODEL='your-installed-model-id'
./bin/companion listen -limit 5
```

The example assumes you run a compatible model service at that address. Set `COMPANION_MODEL_KEY` privately if the provider uses bearer auth. With `chat`, the listener sends a non-streaming JSON request with `model`, `messages` and `max_tokens` and reads `choices[0].message.content`. Pick any local or hosted model that accepts this format. A chat subscription alone supplies no model endpoint to this program.

In the game press **Enter**, type `/ask How do I pick up a key?` and press **Enter** again. A pending question can be answered as soon as you start the listener. Press **F2** to end sharing. **Ctrl+C** stops the listener. F3 is unnecessary. The listener has no gameplay commands, even if shared play is enabled.

**Data boundary.** Connecting the model sends your question, the panel name and the first page's visible object names, verbs and relative coordinates to the URL you chose. A worker may also supply an advice guide and let the model request structured game reports. Names may identify other players. Leave secrets out of questions. The program omits chat lines, screenshots, inventory IDs, raw responses and board credentials. It keeps no conversation history. The game and your provider may retain their own records. Only use endpoints you trust.

The foreground loop waits up to eight seconds per board call. Idle waits make no model requests. The default listener has no cap. Use `-limit N` to set one. A lost grant, unavailable seat, failed request or uncertain receipt ends the run. Check the game before restarting. Restart after changing realms. A newer question replaces the old one. Exultimate compares text and visible revisions, so identical questions are ambiguous. Version 1 companion tools use question IDs.

### Kitty Planets private questions

Enable `kitty-planets` in your player profile. Use a worker with the
[private question tools](https://github.com/pridkett/kitty-planets).
The dashboard helper and `companion run` handle pending Kitty Planets
questions alongside other games when you have Player read and write grants.
On an older board without companion registration, use a separate listener.

```sh
./bin/companion listen -game kitty-planets -limit 5
```

Join a seat under the same board account and type `/ask What can I build?`
in the door. Press Enter to share that question and summaries of your
selected owned colony and ship. Other Player keys for the same account
can also see the open request. Use `/cancelask` to withdraw or `/tip` to
review the last answer. Changing your draft invalidates pending advice.
This listener never orders or submits.

## Development

Install [AgentTerm](https://github.com/pridkett/agentterm) on your PATH and run `./scripts/check.sh` with Go 1.26.5 or later. It checks formatting, runs tests and vet, builds a standalone binary and drives the demo and live dashboard in both ANSI and Kitty profiles. The tests use local fixtures and require no board key or model service.

Follow the [local release checklist](docs/RELEASE.md) for reproducible
macOS and Linux arm64 and amd64 archives, checksums, verification and upgrades.

The Go module lives independently of the neighboring door games. All runtime interaction goes through the board and model interfaces. Test terminals with AgentTerm. Keep board tokens, generated notes and game captures out of source control.
