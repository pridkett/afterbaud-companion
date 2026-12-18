# A dedicated Exultimate visit

Use a separate non-operator board account, a dedicated player key and
the board alias of that account. Configure the world and worker for
[headless play](https://github.com/pridkett/exultimate/blob/main/docs/MCP.md#headless-login).
Both must support `join_fresh`. The regular assisted installation stays
under the terminal player's control. A new world's first caller can own
the opening, so log in the intended owner first.

```sh
companion play -profile lantern -game exultimate -character Lantern \
  -create -turns 32 -duration 2m -deterministic -file
```

Use `-create` only on an account allowed to register a character. Even on
a return visit the worker has no existing-only admission option. It
checks the exact alias, reserved player and grant, and refuses a live
terminal or headless session, including one using the same grant.

## Objective

The companion checks the visible agent badge before moving. It accepts
the offered appearance and skips lessons. During the opening it waits
through scripted scenes, follows single Continue prompts and stops at
the first reply choice. In the world it surveys page zero and attempts
at most one approach to a visible Talk target. It never uses the target,
answers for the player, enters an arch or requests images. This fixed
objective makes no model calls.

Each gameplay attempt costs one of the authorized turns. The step limit
adds 32 for waits, the roster and discarded proposals. A changed view
invalidates a pending move. An interrupted walk ends the visit. A new
visit starts with a full observation and no saved object handles.
The private notebook records the next objective. Omit `-file` to keep
the checkout local for review.

## If the connection drops

Only a verified session can be returned by `leave`. The companion checks
that the worker echoed its handle before filing the checkout. It stops
gameplay on terminal activity or lost permission and never reopens a
session during the visit. A lost action response may get one exact
retry with the same ID within ten seconds under the same grant and
budget. A lost join or leave response is never retried. An unresolved
write blocks further writes, including cleanup, until reconciliation.
Check the [journal](JOURNAL.md) and let the seat expire after a minute
of inactivity. Expiry alone cannot establish an action's outcome.

## Local checks

```sh
GOWORK=off go test -race -count=1 ./internal/shift -run TestExultimate
./scripts/check.sh
```

The fixtures include missing capabilities, unmarked or assisted players,
takeover, expiry, a dropped reply, stale targets, interrupted routes,
turn exhaustion, release verification and checkout. Use only temporary
saves and private game data for live checks.

For a real local worker run, point `EXULTIMATE_DIR` at an Exultimate
checkout and `EXULTIMATE_DATA` at the Black Gate STATIC directory, then
run `./scripts/headless.sh`. Two temporary Go overlays connect the
client to a disposable world and simulate a dropped receipt, expiry,
another grant, another controller and a terminal. The client uses local
fixtures for board presence and checkout. No credentials are required.
