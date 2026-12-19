# Player dashboard

Run `./afterbaud-companion` after `go build` or `companion` if installed.
With a saved profile, enabled games and a hints model, Companion connects to
the board automatically on launch and after setup. Listening while idle makes
no model calls and spends no turns. If a helper already runs for this profile,
the dashboard attaches and preserves its current state, including a pause.

To start manually, set `auto_listen = false` under `[dashboard]` in the
file shown by `companion config path`. The default is `true`.

## Start in one terminal

1. Press **Enter** to pair a board if you have no profile. Companion selects
   `default` when present or the first saved profile alphabetically.
2. Leave the window open and use the [in-game shortcut](GAMES.md).
   **J** cycles the shortcuts while listening. The last activity shows the
   game and reply source without displaying your question.
   Press **A** before starting or while this dashboard's helper is available
   to [ask a private question](../README.md#ask-across-games). A running
   helper shares its model, game selection and remaining budget with Ask.
3. **P** then **Y** pauses listening. **R** then **Y** resumes it.
   **S** then **Y** stops the helper and returns to the start screen.
   That profile stays stopped for this session until you press **Enter**
   for all readable games or **L** for the game highlighted with **Up/Down**.
4. While stopped, **B** cycles profiles and **N** adds one. **I** opens model
   setup for hints and daily play. **G** scans game access. **T** then **Y**
   tests the model with one fictional question that may incur charges.
5. **Q** quits and stops a helper started here. If you opened the
   dashboard on an existing helper, **Q** leaves that helper running.

## Attach to a separate process

To keep the helper running after closing the dashboard, run these
commands in separate terminals under the same operating system account
and configuration directory.

```sh
companion run -profile home -models models.json
```

```sh
companion dashboard -profile home -kitty
```

Omit `-models` to use the usual hints settings. Omit `-profile home` in
both commands for the default player. The separate dashboard loads the saved
profile and polls the local service and records once per second.
It does not connect to a board or resolve credentials. The helper
verifies the board identity when connecting. A paired profile can exist
even when its helper is stopped. Only the helper can report live status.
The legacy `listen` command and SysOp feedback process have no player
dashboard controls.

The dashboard follows terminal resizes down to 60 × 18. Below 24 rows the banner folds away. With `-kitty`, the dashboard checks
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

Press **D** on the start screen or run `companion demo` to explore fictional data offline.

## Local verification

`./scripts/check.sh` builds the binary and exercises both dashboards in
AgentTerm ANSI and Kitty profiles. The live fixture runs a real local
controller with simulated work, switches a model, disconnects, resizes
to 64 × 18, 100 × 30 and 80 × 24, reconnects and detaches. It checks
terminal settings, secret markers, service continuity and image uploads.
Use `go test -count=1 -v ./internal/deck` for frame sizes and update bytes.
