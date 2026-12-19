# Survey a Kitty Planets fleet or draft one hold

Join in the door yourself and exit. Enable `kitty-planets` with Player
read and write access in your profile. Replace `Pilot` with your exact
captain name as shown on the scoreboard. The first command checks the
installed tools. The second reads the season, turn, world and ship counts.

```sh
companion scan -profile home
companion play -profile home -game kitty-planets -character Pilot -deterministic
```

To draft a hold, replace `1` with the positive ID of one of your ships
visible on the first report page. This saves a real order. Review it
before submitting in the game. A hold can interrupt travel when executed.

```sh
companion play -profile home -game kitty-planets -character Pilot \
  -hold-ship 1 -turns 1 -deterministic
```

Both jobs use zero turns, resources and model calls. The common CLI
requires a positive turn limit. The host turn number is shared across
players and supplies no personal turns-remaining balance. The checkout
omits that field, captain, ship, fleet, drafts, news and receipts.
Preview with `companion report show -profile home -id VISIT_ID` or add
`-file` to play for verified delivery. [Night Shift](NIGHT.md) takes the
same arguments.

## Player capabilities

The standard prefix is `planets_`. Look for `solo=kitty-planets`.
The job requires the verified `report` and `draft_hold` input schemas
and the board's private presence and activity tools. If scan says
`solo=no`, check the Player grants and upgrade to a
[worker with draft receipts](https://github.com/pridkett/kitty-planets/commit/212e4f0bf3ccdfaab76210b5268a099da783a9f6)
before reconnecting. Older workers can still offer private tips.

| Player tool | Effect and companion support |
| --- | --- |
| `report` | Free read of the captain's sensors, scores, drafts and news. The job uses page one only, up to 25 ships and 25 orders. |
| `draft_hold` | One free draft write, only for an owned ship with an empty draft. No replacement or submission. |
| `rules`, `routes`, `preview` | Free reference, travel estimates and order validation. Unused by this job. |
| `order` | Can join, edit, clear, recall or submit. The last submission can run the host and execute costly orders. Disabled because this tool lacks a replay receipt. |
| `look`, `wait`, `advise` | Separate private tips only, zero game turns. A submitted question can cost a model call. |

The job never calls operator tools or opens a game session. The private
report's seat selects the score row, whose name must match exactly.
A terminal or console takeover stops the job. Drafting requires an active
human captain, an open turn and a current `season-turn-seat-version`
revision. A paused, expired, finished or submitted turn blocks the write.
A changed revision cancels the proposal. There is no session to release.
An unsubmitted order can expire at host time.

The worker saves the last receipt with the draft. On a lost reply the
job checks the report again and can retry once within ten seconds using
the same grant, revision, ship and action ID. The receipt must echo that
ID and ship with the next draft version. A fresh report must confirm
that one hold and the same turn. An uncertain receipt blocks filing and
further play. Inspect the [journal](JOURNAL.md) and game before retrying.

For `advice=board+listen(kitty-planets)`, use the dashboard or `companion run`.
If the board only supports `advice=listen(kitty-planets)`, use
`companion listen -profile home -game kitty-planets -limit 5` with a
[configured model](MODELS.md). In the door use `/ask` to share a question
and selected colony and ship summaries, `/cancelask` to withdraw or
`/tip` to review. Changing the draft invalidates a pending question.

## Local verification

The fixture covers schema drift, captain identity, seat takeover,
stale reports, occupied drafts, uncertain receipts and checkout privacy.
The optional executable test starts a fresh private galaxy, seeds a
captain, drops the first successful response and verifies one saved hold
after replay. Board permissions, presence and checkout use local fixtures.

```sh
GOWORK=off go test -count=1 -run TestPlanets ./internal/shift
tmp=$(mktemp -d)
(cd ../kitty-planets && GOWORK=off go build -o "$tmp/kitty-planets" ./cmd/kitty-planets)
KITTY_PLANETS_BIN="$tmp/kitty-planets" ./scripts/check.sh
```
