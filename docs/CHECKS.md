# Verification record

The preview was exercised on macOS arm64 with Go 1.27.4 and AgentTerm. The standalone project requires no local module replacements. Run the commands in the [README](../README.md) from its root.

## Automated checks included

- `go test ./...` covers both banner formats, terminal navigation, discovery, distinct bearer keys, minimal context, an idle wait, a private question, the latest revision, loss of consent, superseded questions, a read-only grant, slash-prefixed model output and uncertain delivery. The tests use local HTTP fixtures. No paid inference or live player account is needed.
- `go test -count=1 -v ./cmd/companion ./internal/profile` covers guided and headless setup, private files, rotated credentials, identity changes, admin rejection, legacy boards and two paginated catalogs with the same game ID. The fixtures fail if discovery invokes any game tool.
- `go test -race -count=1 -run 'TestService|TestPrivateControl' ./cmd/companion ./internal/service` drives the service with a loopback MCP board and blocking chat endpoint. It drops a connection, refuses a duplicate owner, verifies heartbeats while thinking, pauses inference, resumes, observes HTTP 529 Retry-After, rejects a stale reply, accepts its replacement, exhausts the budget and stops and restarts the service. It also checks private socket permissions and recovery after an unclean exit.
- `go vet ./...` checks the Go packages.
- The stripped, cgo-disabled binary measured about 8.3 MiB on macOS arm64. The Linux amd64 cross-build measured about 8.7 MiB. The ELF file was verified as statically linked. Linux execution has not been tested.
- `./scripts/check.sh` runs the standalone checks with `GOWORK=off` and `CGO_ENABLED=0`. AgentTerm verifies the ANSI title or Kitty image at 80 × 24, then checks scenario changes, queue and report tabs, disconnect and quit.
- [The local pairing gate](PAIRING.md) runs real game sessions and privacy checks against a disposable Afterbaud board. Run it twice for release verification.
- [Shared play measurements](MEASURE.md) cover both Exultimate campaigns with AgentTerm, slow inference, hidden-world comparisons and dedicated headless visits.

## Optional terminal screenshots

Save the following AgentTerm script as `demo.txt` in a temporary directory named by `$out`.

```text
sleep 550ms
shot tips.png
keys space
sleep 170ms
shot shared.png
keys 2
sleep 170ms
shot night.png
keys 3
sleep 170ms
shot reports.png
keys q
```

```sh
agentterm run --cols 80 --rows 24 --cell 10x20 --profile kitty \
  --out "$out" --script "$out/demo.txt" -- "$PWD/bin/companion" demo -kitty
```

Repeat with `--profile ansi` and omit the final `-kitty`. Confirm the banner, labels, selected tab, mock queue and offline marker. No original game screenshots or data are bundled.

## Cross-project check performed separately

An isolated integration test ran the real Afterbaud web broker from the [board integration](https://github.com/pridkett/afterbaud/pull/206), the [Exultimate worker](https://github.com/pridkett/exultimate/pull/404), a temporary world and a graphical AgentTerm terminal. The test created a disposable in-memory player and an expiring key limited to that game. It ran the compiled companion's `scan` and `listen -limit 1` against the loopback board. A second local HTTP fixture returned a fixed model answer.

After F2 and a private question, the scanner found the authorized tools, the worker acknowledged the tip, the answer appeared in the player's game window and the listener exited at its call limit. The test verified delivery. It did not evaluate a model's knowledge, change a live installation, file a real report or run an autonomous turn.

## Known boundaries

The legacy `listen` command expects the built-in Exultimate installation on the unified endpoint. It stays active only while the player shares a session. It has no background reconnect, cost accounting beyond the per-run call cap, paired device identity, durable memory or model failover. The live game can change between observation and acceptance. Check the session before retrying a failed delivery.

## Autonomous shift gate

From the companion root with Go and Python 3, use local checkouts of
Afterbaud and the native PIT! worker supporting [practice play](PLAY.md).
Run on macOS or Linux.

```sh
AFTERBAUD_DIR=/path/to/Renegade THEPIT_DIR=/path/to/thepit ./scripts/shift.sh
```

The gate builds the CLI and worker and uses a Go test overlay in Afterbaud.
Every case gets a new in-memory board, private home, temporary game world,
expiring player credential and level 1 fighter with 10 HP and 200 gold.
The CLI runs setup, scans and reloads the saved profile. A loopback chat
fixture selects option 0 (advance or strike). Each request reserves one
simulated millionth against a budget of 64, reduced to one in the budget
test. No production endpoint, paid inference, game assets or player keys
are needed. The script removes the temporary files on exit.

### Sample trace

One macOS arm64 run with Go 1.27.4, Afterbaud `59121a9` and PIT! `648a358`
took 10.13 seconds excluding compilation. Counts include discovery and
recovery. MCP counts HTTP requests reaching the fixture, and model counts
chat requests. Steps count applied inputs once. The real game rolls combat
and worker startup can require another scan, so counts and times vary.

| Case | Time | MCP | Model | Open / closed | Steps | Heal / deposit | Replays | Checkouts |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Two complete jobs | 1.407 s | 162 | 10 | 2 / 2 | 24 | 1 / 1 | 0 | 2 |
| Lost deposit receipt | 0.635 s | 115 | 8 | 1 / 1 | 17 | 1 / 1 | 1 | 1 |
| Crash during checkout | 0.914 s | 119 | 8 | 1 / 1 | 17 | 1 / 1 | 0 | 1 |
| Disconnect | 2.144 s | 182 | 16 | 3 / 3 | 23 | 1 / 1 | 0 | 2 |
| Stale prompt | 2.169 s | 157 | 11 | 3 / 3 | 19 | 1 / 1 | 0 | 2 |
| Low budget | 1.291 s | 133 | 7 | 3 / 3 | 16 | 1 / 1 | 0 | 2 |
| Human return | 1.381 s | 149 | 10 | 3 / 3 | 18 | 1 / 1 | 0 | 1 |

The gate checks the private roster after each process exits, verifies the
step sequence, charges and bank balances, then reads the journal and
exports notes offline. The second normal job must open an existing fighter
with the previous balance and its own visit ID.

- After a deposit commits, the test drops its response. Only identical
  input at the same step with the same balance passes. In a separate case
  SIGKILL lands after the board saves a checkout and before the CLI gets
  its receipt. Fresh processes reconcile and retry by the original visit ID.
  The board must see one checkout.
- The test disconnects a presence check, sends a stale prompt expectation,
  limits planning to one call or starts the board's terminal presence hook
  during planning. This last case simulates a returning human without
  typing into another game session. The CLI must release its own console
  and leave the human seat intact. It cannot file while that seat is busy.
- These four cases stop before the first combat move, or after one move
  for low budget. A second play command must refuse the saved fight
  without advancing it or calling the model. Only an explicit `-resume`
  completes it. Two checkouts represent separate paused and finished visits.
  Human return allows only the finished checkout after the human leaves.
