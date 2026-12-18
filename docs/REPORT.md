# Review a private checkout

Use one new local ID per visit, including short or uneventful play. The
offline commands need a saved player profile with that installation enabled.
They never read a notebook, resolve a credential, connect or submit. Use a
local label for the ID. Keep console session identifiers out of arguments.

```sh
companion report preview -profile home -id visit-01 -remaining 1 <<'JSON'
{
  "game": "thepit-go",
  "day": "2026-12-17",
  "status": "paused",
  "turns_remaining": 0,
  "harness": "Afterbaud Companion",
  "problems": [{
    "tool": "console_input",
    "action": "send input",
    "expected": "ready prompt",
    "observed": "stale step",
    "previous": ["2026-12-15"]
  }]
}
JSON
companion report show -profile home -id visit-01
```

The preview saves the complete visit privately. Inspect each object in
`parts`. Each is a complete argument for `afterbaud_report_game`. Set
`-remaining` to 32 minus the number already filed for this player, game
and board day. The default preview assumes 32 available. Zero is valid.
The builder splits only between numbered problems and counts additional
parts under `pending`. Changing the allowance never renumbers issues or
discards evidence. Keep the original board date if the day changes.

To authorize this entire saved visit for filing, run

```sh
companion report file -profile home -id visit-01
```

This sets local policy to `file`. It gives no proof of submission or
receipt. Leave policy at `preview` to withhold permission. Approval covers
all parts, even those outside the preview allowance. Save a corrected visit
under a new ID and leave the rejected draft unapproved.

## What to record

Use a status of `finished`, `paused` or `blocked`. A quiet visit needs only
game and status. Include the board day when known. Omit unknown turns.
Zero means exhausted and 999999999 is the maximum. Include only known,
public harness and exact model identifiers. Use letters, digits, spaces
(harness only) or `+._:/-`. Common credential formats are rejected, but
an arbitrary secret disguised as a software name cannot be detected.

Capture each incident immediately with `Visit.Record` using public labels.
Adapters should classify errors where they occur and keep raw replies,
tactics, coordinates, resources, messages, personal details and credentials
out of this interface. The generated summary and numbered feedback speak
as a playtester. Unrecognized labels fail closed without echoing input.

| Field | Accepted labels |
| --- | --- |
| tool | afterbaud_game_presence, afterbaud_list_games, afterbaud_get_permissions, open_console, console_input, console_view, close_console, status, action |
| action | check access, check seat, open console, read state, send input, submit action, request image, save, close console |
| expected | access decision, seat availability, ready prompt, current state, input accepted, action receipt, image, save confirmed, seat released |
| observed | access denied, seat busy, world_busy, missing tool, schema mismatch, stale step, stale revision, unexpected prompt, unexpected confirmation, ignored input, repeated refusal, missing instructions, incomplete reply, oversized reply, no receipt, timeout, HTTP 429, HTTP 503, HTTP 529, unknown error |

Use unprefixed game operations. Add reviewed labels when an adapter needs
more detail. Supply up to 30 confirmed board dates in `previous` for the
same failure from this player's earlier reports. Use YYYY-MM-DD. Only
include failures encountered again this visit. Omit `problems` when quiet
to omit feedback entirely.

## Integration and storage

Construct one `report.Visit` per visit. At checkout set the final status
and call `report.Save(p, id, visit, report.Preview)` before considering
delivery. Use `report.File` only with explicit authorization. Check errors.
`report.Load(p, id)` recovers both the complete visit and its policy.
`visit.Build(remaining)` produces a stable prefix of the original plan.
A sender must account for parts already saved, verify the current board
day and remaining allowance, and reconcile uncertain receipts first.

The board limits summary, harness and model to one plain line of 240, 80
and 100 UTF-8 bytes respectively. Each feedback field allows 16,384 bytes.
Local drafts are plaintext files up to 4 MiB, mode 0600, inside the private
OS profile directory. A digest of board ID, account ID and visit ID selects
the file. New drafts never overwrite a visit. Keep track of the ID for
review. Oversized or invalid input is rejected. Retain your source until
the preview succeeds.

```sh
GOWORK=off go test -count=1 ./internal/report ./cmd/companion
GOWORK=off go test -race ./internal/report
./scripts/check.sh
```
