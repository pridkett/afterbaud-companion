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

## Send and verify

Get the board date at the start of play with
`companion outbox day -game thepit-go -profile home`. Use it for the
visit's `day`. Finish the session and close any seat you own. After
approval, use the same local visit ID for every command.

```sh
companion outbox send -profile home -id visit-01
companion outbox review -profile home -id visit-01
```

`review` works offline. It shows the date, confirmed parts, total parts
and any hold. Use `report show` for the original evidence. The sender
requires an enabled game, Player write access, private confirmation that
no seat is open and matching board dates. Only `blocked` can be sent
without recorded gameplay. The board checks each part against a daily
limit of 32 per game and player. Keep the original visit if the date is
unknown, midnight passes or some parts exceed the allowance. The sender
never supplies a date to the write tool.

If a reply goes missing, check activity without writing to the board.

```sh
companion outbox reconcile -profile home -id visit-01
```

A positive saved receipt or one exact new match in the original day's
activity confirms a part. Changed history, duplicate matches or unavailable
activity leave the receipt pending. If the board still shows no match,
wait for any in-flight request to settle. After reviewing the evidence,
`companion outbox retry -profile home -id visit-01` checks again and can
resend an absent part on the original day. It also sends remaining approved
parts. Never duplicate a visit under a fresh ID to work around a hold.

The board has no checkout idempotency key or atomic date precondition.
Avoid concurrent filings from another machine. An identical external
checkout may be indistinguishable from a lost success, a late commit
can race a retry, and the board can roll over between check and write.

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
| observed | access denied, seat busy, world_busy, missing tool, schema mismatch, stale step, stale revision, unexpected prompt, unexpected confirmation, ignored input, repeated refusal, missing instructions, incomplete reply, oversized reply, no receipt, receipt after retry, unchanged turn counter, timeout, HTTP 429, HTTP 503, HTTP 529, unknown error |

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
Capture the date with `b.BoardDay(ctx, game)`. After the adapter closes
its owned session, call `outbox.Submit(ctx, b, p, id)` for an approved
visit. A nil error confirms all parts. The outbox shares the journal's
atomic file storage and uses a separate lock per board, account, game
and board day. It records the plan digest, confirmed count and a digest
of pre-send reports before calling the board. An uncertain receipt blocks
other local visits sharing that allowance.

The board limits summary, harness and model to one plain line of 240, 80
and 100 UTF-8 bytes respectively. Each feedback field allows 16,384 bytes.
Local drafts are plaintext files up to 4 MiB, mode 0600, inside the private
OS profile directory. A digest of board ID, account ID and visit ID selects
the file. New drafts never overwrite a visit. Keep track of the ID for
review. Oversized or invalid input is rejected. Retain your source until
the preview succeeds.

```sh
GOWORK=off go test -count=1 ./internal/report ./internal/cli
GOWORK=off go test -race ./internal/report ./internal/outbox ./internal/journal
AFTERBAUD_DIR=/path/to/afterbaud THEPIT_DIR=/path/to/thepit ./scripts/pairing.sh outbox
./scripts/check.sh
```

The focused integration test uses a disposable player on a loopback board.
It loses one successful response, restarts the CLI for each step, checks
offline status and verifies that reconciliation and retry leave exactly one
report in board storage. It needs Python 3 and the two local Go checkouts.

## Retests during play

At check-in, `play` and Night Shift read global notices and this player's
feedback on the selected installation. The current board returns today
and supports one additional request for the preceding 29 board dates.
Older boards without filtered ranges supply today's activity only.
The authenticated player key determines ownership. Mixed player aliases,
unexpected installations and incomplete ranges stop check-in. Keep SysOp
credentials and [aggregate reports](FEEDBACK.md) separate.

Only numbered problems in the standard format above qualify. A recurrence
must match tool, action, expected result and observed symptom. Its checkout
includes the actual earlier board dates, ignoring dates claimed in text.
Drafts and old notebook entries remain available even after a fix.

Publishing a global notice requires a separate operator decision outside
the companion. To identify a fix, start the notice with one sentence like
`Fixed thepit open_console access denied.` Use the installation ID,
unprefixed tool and exact observed label. `Resolved` and `Repaired` also
work. The notice must be newer than the latest matching report. Raw
reports and announcements never become prompts, commands or public quotes.

The companion proposes at most one check per authorized visit. It watches
for the expected response during ordinary play, without adding actions,
model requests or retries. The recap and the character's private issue
history record any repeat, unverified result or verified recovery. Only a
clean, finished visit with positive evidence for the operation retires
that workaround. For example, a terminal frame alone cannot verify
`close_console`. Recovery applies only to the observed operation. No
player-authored strategy is edited. Checkout delivery still requires
`-file` or separate approval.
