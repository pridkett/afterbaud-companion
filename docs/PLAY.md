# One practice bout in The PIT!

Use a saved profile with Player read and write access to the native
`thepit` or `thepit-go` installation, private seat checks, board activity
and stepped console tools. The worker must support `new_only` and, unless
you authorize creation, `existing_only`. Use your exact fighter name.
On first entry the game creates a fighter with your board alias. Confirm
that alias before authorizing creation. A mismatch stops all further play.

For an existing level 1 or 2 fighter, run one bout without inference or
report delivery. This **plays the game** and deposits all pocket gold.

```sh
companion play -profile home -game thepit -character Traveller -deterministic
```

To authorize registration if needed, paid healing and checkout submission,
use the following command. This example assumes a **free** planning route
in your [model profiles](MODELS.md).

```sh
companion play -profile home -game thepit -character Traveller \
  -create -heal -file -models models.json -call-micros 0 \
  -turns 64 -retreat-hp 5 -calls 32 -duration 3m
```

## Limits and effects

- One new seat, one trainee. The door can spawn a group at level 3.
  The adapter checks the structured menu, current stats and gear, then
  rechecks the trainee roster and round after every key. It refuses duels,
  other monsters and unexpected prompts. No chat, challenges, shopping,
  ammunition, magic, loot swaps or withdrawals.
- The default retreat threshold is 5 HP. A new bout requires more HP.
  At or below the threshold during combat, the next permitted choice is
  retreat, **which counts as a loss**. A single attack can still kill the
  fighter. Defeat costs half the purse, rounded up. The adapter takes free
  revival after defeat and, only with `-heal`, pays for full healing if
  affordable. It deposits the remaining purse if the whole amount fits,
  checks the balance, returns to town and closes.
- The planner receives the game, fixed practice goal, numeric combat facts
  and two options, advance or strike, and wait. It receives no notebook,
  alias or transcript. The deterministic route always advances or strikes.
  The command stops on unavailable inference, invalid output or spent
  budget. It never silently switches planners.
- Supply a conservative maximum input plus output price per call with
  `-call-micros` and a total with `-spend-micros` in millionths of your
  currency. Total spend defaults to zero. Use zero per call only for free
  inference. The player supplies the price bound. Both the model profile
  and the job limit requests. Defaults are 32 calls, 64 combat choices
  including retreat, and three minutes. The turn limit accepts 1–480.
  The door meters time, so checkouts omit remaining turns.

## Review and recovery

At check-in, the companion may propose a [retest](REPORT.md#retests-during-play)
based on your previous feedback and an operator's fix notice. It watches
the same bout without spending additional turns.

The command prints a local visit ID before entry and a short recap at
the end. [Private notes](NOTEBOOK.md) record visible state, results and
next steps. Use `companion report show -profile home -id ID` to inspect
the saved checkout. Only `-file` requests delivery after confirmed closure.
If delivery is uncertain, use [outbox reconciliation](REPORT.md) with
that same ID. Do not play another bout to retry a report.

Budget exhaustion can leave the fight saved. Check the game and
[journal](JOURNAL.md) first. An unresolved action blocks new writes.
To finish a saved single trainee bout on a fresh seat with a fresh budget,
use `-resume` without `-create`. Omit it for ordinary visits. No unattended
continuation runs in the background.

```sh
companion play -profile home -game thepit -character Traveller -resume -deterministic
```

## Local checks

Run `GOWORK=off go test -count=1 -v ./internal/shift` for seeded player
panels, a disposable local profile and a loopback planning endpoint.
The tests inspect individual keys, health, balances, notes, seat closure
and checkout receipts. Run `./scripts/check.sh` for the full offline suite.
