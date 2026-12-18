# Night Shift

Use a saved Player profile and the built-in game IDs from
`companion help play`. Each job has the same effects, risks and individual
limits as `play`. Use `companion scan -profile home` to check solo support
first. Custom installation names can use `play` directly.

Save a private `night.json` containing one list of arguments per game.
Each installation can appear once. Replace both sample character names
with exact existing names. Keep credentials out of the file.

A job can omit `--game` when a saved profile supplies the choice. If several
games are enabled, the terminal prompts for each missing ID. The resolved
IDs are part of the daily plan. For unattended runs, put `--headless` on
the night command and specify any ambiguous profile there and any ambiguous
game in its job. Include explicit IDs to preview without a saved profile.

```json
[
  ["-game", "thepit", "-character", "Fir", "-turns", "48", "-duration", "3m", "-deterministic"],
  ["-game", "bre-native", "-character", "Example", "-turns", "1", "-deterministic"]
]
```

The [practice bout](PLAY.md) risks defeat and deposits pocket gold.
The [economic year](BRE.md) allows ordinary upkeep and feeding. Both
save a local checkout. Add `-file` to an individual list to authorize
delivery. For planning instead of deterministic choices, remove
`-deterministic` and include `-calls`, `-call-micros` and `-spend-micros`.
Use a conservative per-call cost bound in millionths of your currency.
Set `-models models.json` on the night command or set
`COMPANION_MODELS`. The [planning route](MODELS.md) also caps total calls
across jobs. A crashed job reserves its full remaining allowance.

For [Kitty Planets](PLANETS.md), use the exact captain name. A survey
leaves orders alone. Adding `-hold-ship` and an owned ship ID authorizes
one free draft hold in an empty draft on **each scheduled run**.
Review the ship ID and draft before submitting in the door.

## Preview and launch

```sh
companion night preview -profile home -plan night.json
companion night once -profile home -plan night.json
companion night watch -profile home -plan night.json -at 03:15 -zone America/New_York
```

Preview works offline. **Both launch commands play real turns.** Use
`once` to run immediately or keep `watch` in the foreground for daily
runs. Watch loads the plan and profile on launch. Restart it after edits.
Ctrl+C stops the process. A pause or error ends the watcher.

Watch polls the local clock every 15 seconds. Specify a 24-hour time and
an IANA zone. A missed time runs on the next check that local date,
including after a spring clock gap. Older dates are discarded. A repeated
hour cannot start a second run. Each scheduled date is consumed when the
queue starts. Use `once` to finish pending work after restarting that day.

The board date determines eligibility even when local midnight differs.
One player on one board shares a daily plan and run ID across local
profiles. Keep argument order and model settings unchanged for that day.
A backward board date stops play. The next board day starts a fresh
queue. These safeguards cover Night Shift on this computer. Separate
machines and direct `play` commands have independent authorization.

## Handoff and recovery

```sh
companion night status -profile home
companion night pause -profile home
companion night skip -profile home -game bre-native
companion night resume -profile home
companion night once -profile home -plan night.json
```

Status shows the latest run, visits, outcomes, model usage, known turns
left and checkout state at exit. Keep visit IDs for later review. Skip
applies to a queued or busy game only. Pause before skipping to avoid
racing entry. A pause takes effect at the next action check. Let any
in-flight operation finish and confirm release before taking over.

Night Shift runs one game at a time and shares a local request slot
with the private helper. It requires positive board, account and key
request limits. A busy roster defers entry for 30 then 60 seconds while
other jobs may proceed. A third busy check skips that visit. This wait
never holds an open console. An active question on the same profile or
an observed player takeover pauses the queue until manual resume.

If interrupted, rerun `once` to detect an abandoned visit. Review the
game, [journal](JOURNAL.md) and [checkout](REPORT.md). Keep the original
visit ID. Use `outbox review`, `outbox reconcile` and, only after checking
the result, `outbox retry` or `outbox send`. An unconfirmed delivery holds
the queue until verification or a final quota or board-day hold. A local
preview is a completed checkout decision and stays unsent until approved.
Resume acknowledges your review and clears the pause. Start `once` for
pending games or relaunch `watch`. An already started game never runs
again that board day, even after an interrupted checkout.

## Local checks

Run `./scripts/check.sh` for the clock, queue and CLI tests plus AgentTerm.
Set `AFTERBAUD_DIR` and `THEPIT_DIR` to local checkouts and run
`./scripts/shift.sh` for the disposable board, model and native worker.
The Night Shift scenarios restart after a finished visit, a human takeover
and a process kill during checkout, checking for duplicate actions.
