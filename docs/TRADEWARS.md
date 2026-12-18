# Trade Wars routes

Use a saved profile with Player read and write access to `tradewars-go`.
The board needs private seat checks and the native worker needs ship
identity, revisions and guarded registration.

## Ask about a route

With a helper running via `companion run`, choose **!** at the ANSI
ship command menu when the hint appears. Choose the helper and type a
question. Enter submits the question and the visible sector, exits, port
directions, turns, credits and fighters. Esc cancels. Advice is private
and cannot move the ship. **?** opens the game manual.

## Authorize a trade

This command **plays the game**. On the fresh reference map it registers
Scout, names the ship Pioneer and accepts the default planet name. It
buys five units of organics in sector 124 and sells them in sector 866.

```sh
companion play -profile home -game tradewars-go -character Scout \
  -ship Pioneer -create -trade -to 124 -sell-at 866 -commodity 1 \
  -quantity 5 -turns 12 -cash-reserve 100 -fuel-reserve 0 \
  -max-price 30 -min-price 22 -deterministic
```

Choose sectors for your universe. For an existing trader, **omit
`-create`** and enter the exact trader and ship names. Registration
uses a new console, accepts 1–30 printable ASCII characters per name
and refuses existing traders. The companion confirms the console closed
before checking the ship. It yields to a busy terminal or another console.

- `-trade` authorizes lift-off, directed autopilot, scans, docking and
  trades. Omitting `-sell-at` trades once at `-to` in the direction that
  port offers. Commodities are 0 fuel ore, 1 organics and 2 equipment.
- A ship with a holographic scanner spends one turn scanning before each
  flight. The companion budgets the plotted transit and one docking turn
  before departure. Ordinary warps consume turns and no fuel ore.
  Uncharted lanes can be dangerous. Autopilot can stop mid-flight.
- Price limits are per unit. The second port must cover the purchase
  price. A changed quote is checked again. There is no guarantee the
  second leg will fit or the destination will still buy the cargo.
  Check your ship after any pause. A dangerous encounter can cause losses
  even when a trade would have respected your reserves.
- `-deterministic` accepts an eligible quote. A configured planner may
  decline, subject to the [model budget](MODELS.md).
- [Private notes](NOTEBOOK.md) retain hops, fills, balances and next
  goals. The sanitized checkout stays local unless you add `-file`.
  Lost action replies allow one immediate exact retry. Resolve any
  outstanding [journal entry](JOURNAL.md) before another job.

## Local verification

Run `go test ./internal/shift -run TestTrade` for guard and interruption
cases. To include real registration, transit and trading with a dropped
purchase receipt, build the native door in its own checkout and run

```sh
TRADEWARS_BIN=/absolute/path/to/tradewars go test -count=1 -v ./internal/shift -run TestTradeWarsWorker
```

The test creates a temporary reference world and starts its own worker.
Board grants, presence and checkout delivery use a local fixture.
