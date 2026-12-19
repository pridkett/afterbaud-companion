# Choose a model per task

The model saved by `companion init` handles hints and [daily play](PLAYTEST.md#model-planning).
To use different models, save a JSON file such as `models.json` with your
own server addresses and model IDs. The listener uses `hints` and daily play
uses `planning`. A model check never acts on the board.

```json
{
  "profiles": {
    "desktop": {
      "endpoint": "http://127.0.0.1:8081/v1/chat/completions",
      "model": "local-model",
      "timeout": "20s",
      "context_bytes": 8192,
      "max_tokens": 100,
      "call_budget": 10
    },
    "hosted": {
      "endpoint": "https://provider.example/v1/chat/completions",
      "model": "planner",
      "key_ref": "env:COMPANION_MODEL_KEY_PLANNER",
      "timeout": "45s",
      "context_bytes": 16384,
      "max_tokens": 40,
      "call_budget": 3
    }
  },
  "tasks": {"hints": "desktop", "planning": "hosted", "summaries": "desktop"}
}
```

For local-only inference, remove the hosted entry and point all desired
tasks to desktop. Omit unused tasks. An unconfigured task fails. No redirect,
provider fallback or automatic application retry is allowed.

```sh
export COMPANION_MODELS="$PWD/models.json"
./bin/companion model show -task planning
./bin/companion model check -task hints
./bin/companion listen -limit 5
```

Use `-models FILE` on any of those commands to override the file. With neither
setting, the [TOML defaults](../README.md#configure-defaults-in-a-file) configure
hints and planning. `COMPANION_MODEL_URL`, `COMPANION_MODEL_API`, `COMPANION_MODEL`
and `COMPANION_MODEL_KEY` override `model.url`, `model.api`, `model.name`
and `model.key` or `model.key_file`. The default timeout is 30 seconds,
the context allowance is 65536 bytes and the output cap is 100 tokens.

## Choose a wire format

Choose a provider in `companion init` or set `api` under `[model]` in TOML
or in a named JSON profile. Use the server root or a base ending in `/v1`.
For example, `https://proxy.example.org` with `api = "responses"` sends
a POST to `https://proxy.example.org/v1/responses`. Full URLs still work.
If you omit `api`, Companion recognizes the three operation paths below.
Otherwise the default is Chat Completions, except for the Anthropic host
which defaults to Messages. Other custom paths are used as given.

Use a model ID supported by the chosen API, with forced tool selection
for native planning. Requests are non-streaming. Each question starts a fresh conversation.

| `api` | Example full URL | Credential header |
| --- | --- | --- |
| `chat` (default) | `http://127.0.0.1:8081/v1/chat/completions` | Bearer when configured |
| [`messages`](https://platform.claude.com/docs/en/api/messages/create) | `https://api.anthropic.com/v1/messages` | `x-api-key` |
| [`responses`](https://developers.openai.com/api/docs/guides/migrate-to-responses) | `https://api.openai.com/v1/responses` | Bearer |

For example, replace the entire `hosted` profile value above with the
following object. Replace the model ID and supply your OpenAI API key
privately via the named environment variable. For Anthropic, change
`api`, endpoint and model together and use a separate reference such as
`env:COMPANION_MODEL_KEY_ANTHROPIC` with your Anthropic API key. Direct
provider access requires API credentials and may incur charges. A chat
subscription alone does not supply those keys. Local servers that speak
these formats can also run without a key. Keep all routes on loopback for
local-only inference and check that the server itself runs locally.

```json
{
  "api": "responses",
  "endpoint": "https://api.openai.com/v1/responses",
  "model": "replace-with-your-model-id",
  "key_ref": "env:COMPANION_MODEL_KEY_OPENAI",
  "timeout": "45s",
  "context_bytes": 16384,
  "max_tokens": 256,
  "call_budget": 3
}
```

Messages sends the system instructions separately and uses
`anthropic-version: 2023-06-01`. Responses sets `store` to false and
uses no conversation or previous response ID. For tool calls it carries
opaque encrypted reasoning forward within the same question. Only the
final printable answer reaches the player.

## Private questions and MCP tools

For `companion run`, `companion listen` and the dashboard helper, use a model that supports
function calls. A question starts with the game instructions and available
read-only tool definitions. The model can request one lookup at a time,
inspect its result and ask for another before answering. Each lookup
requires the original player grant and a compatible read-only MCP tool.
The helper binds the account and installation locally. No model-supplied
arguments, console input, mail reads or game actions are accepted.

The worker publishes its own [game skill](ADAPTERS.md#publishing-a-game-skill).
The helper puts its reference in the system prompt and supplies the
matching player tools using the provider's native function format.
Only requested results go to the model. The game author controls which
fields these reads return. Check the guide and eligible tools with
`companion skill -profile home -game bre-native`. Workers without a skill
still receive advice from the question and any available scene.
Idle helpers make no model requests. A compatible Kitty Planets worker
can receive a read for a pending private question while the helper waits.
An unavailable result lets the model explain a missing fact or try another
read. Losing the player grant stops the lookup.

Dashboard **A** and `companion ask` allow general questions. With multiple
games the model receives readable installation IDs. It can request a guide
to enable the corresponding reads, or ask for saved numeric counters across
games with `get_daily_status`. For an individual game, the model can also
request the board dates, play flags, latest checkout status and remaining
turns for today and yesterday. Report text and aliases stay private.
The status comparison can read one skill and its approved
status report per installation. Missing counters remain unknown. Each game
read stays bound to its installation and player grant. In-game questions
and explicit `--game` selections only expose one game's capabilities.

Each tool can run once, with at most three model tool calls per question. Each model
request uses a call from the configured budget, including the final
answer. With one call left Companion asks for a direct answer. The
original question deadline covers the entire exchange.

## Compare routes

```sh
./bin/companion model compare
./bin/companion model compare -live -models models.json
```

The first command runs nine synthetic cases in memory with no board,
network, credentials or settings. Counts and prices are fictional.
Elapsed time measures local processing only. The second command requires
both flags and sends up to three potentially billable requests. Configure
all three tasks and allow enough calls for each shared budget. The
command lists all routes first and stops on the first request error.
To compare models on identical inputs, assign all three tasks to one
profile, then repeat with another file selecting a different profile.

The expected-answer check looks for “east” and two in the lantern hint,
a choice of wait over sprint for a rest goal, and “finished” plus two
and one in the recap. Numbers may be words or digits. A miss can be a
valid response. These checks catch simple regressions and cannot judge
overall quality. Results omit the raw answer.

Live comparisons display elapsed wall time and reported
input and output tokens. A question mark means the provider omitted that
count. Optionally add `"usd_per_million": {"input": 1, "output": 3}` to
a profile, substituting your own rates. Estimated USD uses each reported
count times its rate divided by one million. Cost stays unknown if either
rate or count is unavailable. Estimates exclude special pricing, cache
adjustments and other fees. Check the provider for actual charges.

## What leaves this machine

`model show` works offline. `model check` makes one potentially billable
request with fictional data for the chosen task, using its normal validator.
The check prints the POST URL, model and API. On HTTP failure it shows the
status and a short provider message when available. Use `model show` to
inspect the fields shared during play.
Each request includes task instructions, model ID and token cap.

| Task | Live data sent to the chosen endpoint |
| --- | --- |
| hints | Submitted question, public game title, visible panel, live counters, object names, verbs, relative coordinates, approved tool definitions and requested game readings or rules |
| planning | Game, goal, numeric stats and adapter-supplied options. Daily play adds the game guide, preferences and character story by default |
| summaries | Game, outcome and counts of turns and actions |

Names may identify players. Leave secrets out of questions, model IDs and
URLs. The adapters omit raw transcripts, unsent drafts, chat logs, board
credentials and screenshots. They discard the exchange after each question. The provider may retain
requests. Use HTTPS outside loopback. Supply API credentials privately
via `env:COMPANION_MODEL_KEY` or a named `env:COMPANION_MODEL_KEY_*` or
`keychain:COMPANION_MODEL_KEY_*` entry in the companion credential store.
To use the TOML credential at the same endpoint, set `key_ref` to
`config:model`. Omit `key_ref` for keyless access. Never reuse board secrets.

## Limits

- All limits must be positive. The timeout covers credential lookup and
  the HTTP exchange. Input size counts UTF-8 bytes of the system instructions
  and serialized game data, plus any planning tool definition. Tool-enabled hints count the entire serialized request including prior results. Oversized
  inputs fail before sending.
- Chat and Messages receive `max_tokens`. Responses receives
  `max_output_tokens`. The client rejects reported
  completion usage over that cap. Enforcement of token counts depends on
  the provider. The response body must fit in 1 MiB. Hints are shortened
  to 120 characters and summaries must fit in 240 UTF-8 bytes.
- One run shares a call budget across tasks using the same named profile.
  Failed attempts, timeouts and discarded answers count. A restart resets
  the counter. Daily play defaults to 32 calls across all games in the run.
  Default hints have no call cap. Set `listen -limit N` or a named profile budget to cap requests. Waiting costs
  zero model calls.
- Planning accepts only an index into the supplied list. Chat returns a
  decimal index. Native APIs must return one `choose_option` call with a
  single integer field, for example `{"index":0}`. The selected option
  is untrusted. The caller must verify permission, current state and budgets
  before any action. Planning cannot dispatch game tools.
