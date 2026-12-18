# Explore one hex in The Realms

Use a profile with Player read and play access to `the-realms` and private
seat checks. In the board's player MCP connection, use `list_players` and
copy the entire `rulers[].id`, including `ruler:`. Follow each `next`
cursor with `after` as needed. Replace the example ID before running.

```sh
companion play -profile home -game the-realms -character 'ruler:EXACT_ID' \
  -deterministic -turns 24 -duration 1m
```

This plays the selected ruler. It checks the whole roster (up to 64 pages
of 100), refuses an occupied world and opens a single session. The game
uses its normal first-entry mailbox preferences. The job never creates a
ruler, makes founder choices, enters a site, wagers, negotiates or attacks.
Leave out `-create`, `-heal` and `-resume`. A company can move on the
overland map even before founding, wherever the worker allows it.

## Movement and recovery

The job uses `get_overland` and tries at most one adjacent step within
six hexes of the origin or on a marked road. Deterministic play picks the
least expensive eligible step. With [model planning](MODELS.md) the planner
gets numbered choices and movement costs only. The worker must advertise
`safe_solo_cost` on `move_overland`. It checks the revision, price, absence
of followers and zero wilderness exposure in the movement transaction.
A changed revision permits one fresh plan. An encounter, empty allowance
or lack of a safe step ends the visit without moving.

Here `-turns` limits movement units across attempts. The example allows
the standard maximum price of 12 plus another 12 for recovery. A lost
reply may trigger one exact replay within one minute using the same
session, revision and command ID. The worker returns the saved receipt
without a second debit. Insufficient retry budget or an ambiguous receipt
leaves a pending [journal](JOURNAL.md) entry and blocks further writes.
Check the seat and journal before starting again.

The job verifies the resulting location and balance, ends its own session,
and saves the next objective privately. Inspect the checkout with
`companion report show -profile home -id VISIT_ID`. Add `-file` to the play
command to request verified delivery after closure.

## Private advice

On a live Kitty connection with a helper available for this installation,
press **!** in the adventure hub. Choose a helper, type a question and
press Enter. The ANSI prompt shares the submitted question for this
ruler without sending the game screen. Esc cancels. Dismiss the answer
to restore the graphical tab. The terminal keeps control.

## Local verification

Run the following from the companion checkout with a sibling The Realms
checkout. The integration test runs a disposable worker on a private Unix
socket. It uses a fixture for the board grant and checkout, tries a second
controller, drops a successful reply, reconnects and checks that only two
movement units were spent.

```sh
tmp=$(mktemp -d)
(cd ../therealms && GOWORK=off go build -o "$tmp/therealms" ./cmd/therealms)
REALMS_TEST_BINARY="$tmp/therealms" GOWORK=off go test -count=1 -v -run TestRealms ./internal/shift
(cd ../therealms && GOWORK=off go test -count=1 ./...)
./scripts/check.sh
```
