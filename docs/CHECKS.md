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
