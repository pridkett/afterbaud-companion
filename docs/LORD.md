# One LORD forest search

Use a saved [profile](PAIRING.md) with Player read and play access to
the native `lord-native` installation (or `lord` on a board using that
ID). Register your warrior in LORD first and give the companion the
exact displayed warrior name. The worker must support guarded console
entry, named gate and news prompts, and the forest marker on fights.

This example **plays the game** for up to two minutes and saves the
checkout locally for preview.

```sh
companion play -profile home -game lord-native -character Traveller \
  -deterministic -turns 12 -retreat-hp 8 -duration 2m
```

For a [planning route](MODELS.md) that is free to use, the following
example permits up to six model calls and authorizes [checkout
delivery](REPORT.md) after the seat closes.

```sh
companion play -profile home -game lord-native -character Traveller \
  -models models.json -call-micros 0 -calls 6 -turns 12 \
  -retreat-hp 8 -duration 2m -file
```

## What happens

- The companion asks for a fresh seat and checks the warrior's stats.
  LORD may run daily maintenance, deliver mail or wake you at the inn on
  entry. The companion follows the current location and returns from
  the inn to town. Leave off `-create`, `-heal` and `-resume`. LORD's
  registration and profession decisions require the player. This plan
  never answers a confirmation, buys healing or resumes another seat.
- A search requires a forest fight left and HP above the reserve.
  A random event can replace the monster. The companion can acknowledge
  a page but stops at an unfamiliar decision, challenge or message.
  It never sends a public message or seeks another player.
- Only a marked forest encounter offers the planner attack or run. The
  model gets numeric combat facts, the game ID, the goal and these options.
  The deterministic plan attacks above the reserve. At or below it, the
  companion attempts to run and keeps trying within the combat choice
  limit. A monster can strike first, block an escape or kill the warrior
  in one hit. A loss can cost all carried gold and 10% of experience.
- After one search the companion checks the remaining fights and HP,
  returns to the Town Square and closes its seat. It yields if the
  player returns. On an interruption or exhausted budget, review the
  game, [notes](NOTEBOOK.md) and [journal](JOURNAL.md) before another
  visit. A paused visit does not guarantee a saved battle.

## Private questions in ANSI

Start the question service with a hints route for the same profile.

```sh
companion run -profile home -name Guide -models models.json
```

In your ordinary terminal session, press `!` when the shortcut appears
in town, the forest or the Red Dragon Inn. Choose Guide and submit a
question with Enter. The widget shares the location and your submitted
question. Press Esc to cancel or Enter after an answer to redraw the
menu. The service uses the current terminal's private link and opens
no game console. The usual `?` menu key stays available.

Run `go test -count=1 -v -run TestLORD ./internal/shift` for the offline
prompt, reserve, contention and checkout cases. In the LORD checkout,
`go test -count=1 -run 'TestAgentTermPrivateQuestion|TestExistingOnly' ./internal/game`
exercises the ANSI question and registration guard.
