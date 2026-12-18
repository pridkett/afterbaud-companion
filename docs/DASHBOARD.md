# Player dashboard

After [pairing a player](../README.md), leave the helper running in one
terminal. Attach from another terminal under the same operating system
account and configuration directory.

```sh
companion run -profile home -models models.json
```

```sh
companion dashboard -profile home -kitty
```

Omit `-models` to use the usual hints settings. Omit `-profile home` in
both commands for the default player. The dashboard loads the saved
profile and polls the local service and records once per second.
It does not connect to a board or resolve credentials. The helper
verifies the board identity when connecting. A paired profile can exist
even when its helper is stopped. Only the helper can report live status.
The legacy `listen` command and SysOp feedback process have no player
dashboard controls.

Use an 80 × 24 or larger terminal. With `-kitty`, the dashboard checks
graphics support and falls back to the ANSI banner on timeout. Use
`-contrast` or press **C** for high contrast text. On a smaller terminal,
enlarge the window to restore the controls or press **Q** to detach.

## Read the three views

Use **Tab** or a number key. Press **J** for the next page on long lists.

1. **Live Link** shows the helper state, hints profile, model ID, calls
   left and current objective. The display hides credentials, endpoints,
   questions, answers and player names. Use public model names.
2. **Night Shift** shows the latest recorded board day, queue, objectives,
   reported turns remaining and model calls. A tilde marks reserved calls.
   A recorded running job can survive a crash. Use `companion night status`
   to investigate and `companion night pause` to pause the scheduler.
3. **Reports** counts checkout parts for that shift. Use `-id VISIT` to
   include one additional local visit. Pending includes previews and
   retained parts. An unknown receipt needs review. Use the
   [outbox commands](REPORT.md) privately to resolve it. The display
   never sends a report or opens another player's activity.

## Control the helper

Press **Y** to confirm a change or **N** to cancel.

| Key | Effect |
| --- | --- |
| P | Pause the helper. Cancel active work and leave the board. |
| X | Disconnect from the board and stay offline until resumed. |
| R | Resume with the remaining budget. Invite the helper again in the game. |
| M | Cycle other configured profiles with calls left. Confirm to route future private requests to the selected model. |
| S | Stop the helper process. Start it again with `companion run`. |
| Q | Close the dashboard. A running service continues. |

Model selection uses the profiles loaded at helper startup. Check their
destinations privately before selecting one. Any configured profile,
including a remote planning provider, can receive [live hints input](MODELS.md)
after confirmation. Charges may apply. Switching cancels current work and
reconnects a running helper. A paused or disconnected helper stays offline.
Switching back preserves spent calls. Changes last until the helper exits.
These keys have no effect on a separate Night Shift or a player's console.

`companion demo` and bare `companion` remain offline with fictional data.

## Local verification

`./scripts/check.sh` builds the binary and exercises both dashboards in
AgentTerm ANSI and Kitty profiles. The live fixture runs a real local
controller with simulated work, switches a model, disconnects, resizes
to 64 × 18, 100 × 30 and 80 × 24, reconnects and detaches. It checks
terminal settings, secret markers, service continuity and image uploads.
Use `go test -count=1 -v ./internal/deck` for frame sizes and update bytes.
