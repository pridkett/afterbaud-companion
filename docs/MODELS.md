# Choose a model per task

Save a JSON file such as `models.json` with your own full chat completions URLs
and model IDs. The listener uses `hints`. The planning and summary adapters
are available for checks and runtime callers. A check never acts on the board.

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
setting, the [TOML defaults](../README.md#save-your-settings) configure
hints alone. `COMPANION_MODEL_URL`, `COMPANION_MODEL` and `COMPANION_MODEL_KEY`
override `model.url`, `model.name` and `model.key` or `model.key_file`. The legacy timeout is 30 seconds,
the context allowance is 65536 bytes and the output cap is 100 tokens.

## What leaves this machine

`model show` works offline. `model check` makes one potentially billable
request with fictional data for the chosen task, using its normal validator.
The command prints the destination, model and live fields before inference.
Each request includes task instructions, model ID and token cap.

| Task | Live data sent to the chosen endpoint |
| --- | --- |
| hints | Submitted question, visible panel, object names, verbs and relative coordinates |
| planning | Game, goal, numeric stats and adapter-supplied options |
| summaries | Game, outcome and counts of turns and actions |

Names may identify players. Leave secrets out of questions, model IDs and
URLs. The adapters omit raw transcripts, unsent drafts, chat logs, board
credentials and screenshots. They keep no history. The provider may retain
requests. Use HTTPS outside loopback. Supply bearer credentials privately
via `env:COMPANION_MODEL_KEY` or a named `env:COMPANION_MODEL_KEY_*` or
`keychain:COMPANION_MODEL_KEY_*` entry in the companion credential store.
To use the TOML credential at the same endpoint, set `key_ref` to
`config:model`. Omit `key_ref` for keyless access. Never reuse board secrets.

## Limits

- All limits must be positive. The timeout covers credential lookup and
  the HTTP exchange. Input size counts UTF-8 bytes of the system instructions
  and serialized game data. Oversized inputs fail before sending.
- The chat endpoint receives `max_tokens`. The client rejects reported
  completion usage over that cap. Enforcement of token counts depends on
  the provider. The response body must fit in 1 MiB. Hints are shortened
  to 120 characters and summaries must fit in 240 UTF-8 bytes.
- One run shares a call budget across tasks using the same named profile.
  Failed attempts, timeouts and discarded answers count. A restart resets
  the counter. The listener also honors `-limit` (default 10). Waiting costs
  zero model calls.
- Planning accepts only an index into the supplied list. The selected option
  is untrusted. The caller must verify permission, current state and budgets
  before any action. The model adapter cannot dispatch tools.
