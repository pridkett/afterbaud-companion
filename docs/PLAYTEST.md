# Autonomous playtesting

Pair a player profile with `afterbaud-companion init`, then use
`afterbaud-companion scan` to check enabled installations and Player grants.
Create your characters in the games first. These commands spend **real turns**
and automatically file a checkout with Afterbaud for each visit.

```sh
afterbaud-companion play BRE
afterbaud-companion play --all
afterbaud-companion play BRE --style merchant --turns 2
afterbaud-companion play --all --profile home --headless
```

Put the game name first. BRE selects `bre-native`. You can also use an enabled
installation ID, including a renamed console game. `--all` visits enabled
games in profile order, one at a time. A single saved profile is automatic.
For multiple profiles, choose at the prompt or pass `--profile`. Headless runs
require an explicit choice when ambiguous.

Companion checks board history, loads the worker's game skill when published
and reads the advertised player status when supported. It finds the current
character from the authenticated game and verifies the identity again in
play. If the game needs help identifying a character, pass `--character`
with a single game and, for SRE, `--galaxy`. An existing save in the middle
of a turn can require manual attention.

## Choosing a play style

Each character has a persistent [profile](NOTEBOOK.md#create-a-character-profile)
in a private notebook. Let the first visit roll a personality or write your
own. For example, apply [Mara's profile](grain-keeper.toml) to an existing
realm named Example.

```sh
afterbaud-companion notebook persona --game bre-native --character Example --from docs/grain-keeper.toml
afterbaud-companion play BRE
```

Priority, habits, risk, aggression and greed affect decisions. For example, two rulers with identical
balances can disagree on whether to buy land or keep cash. Loyalty and
chattiness stay unused in solo play.

| Style | Decisions |
| --- | --- |
| `persona` (default) | Follow this character's saved priorities, habits and dials. |
| `cautious` | Keep a larger reserve, retreat sooner and favor early routes. |
| `bold` | Expand more aggressively, press attacks and explore different exits. |
| `merchant` | Limit land purchases once food capacity is adequate and preserve trading capital. |

`--style` applies only for this invocation. For persistent changes use
`notebook dial` on an individual character. In a game with only one legal
move, every style may do the same thing. All styles obey the same hard limits.

### Model planning

`play BRE` and `play --all` use the model you saved during `init`. The
model sees the game guide, selected stats, legal moves and the current
character's preferences and story. It plays in character by choosing one
of the listed moves. Companion checks that the move is still allowed.
An older worker without a skill uses the built-in game adapter. Inspect a
published guide with `afterbaud-companion skill --game bre-native`.

- Review the character with `notebook persona`. Use `--share-persona=false`
  to keep the story local while sending structured preferences and dials.
  A named style such as `--style merchant` replaces the persona for this run.
- Use `--deterministic` to play with local rules and no model calls.
  This is automatic when you haven't configured a model. If a configured
  model fails, Companion reports the error.
- To choose a different provider, set `--models models.json` or
  `COMPANION_MODELS`. An explicit [model file](MODELS.md) must assign
  a `planning` model. Inspect your settings with `model show --task planning`.

**Model calls may cost money.** Daily play has no default request or
currency cap. The model can make multiple decisions per game turn.
Set `--calls N` to cap requests across the entire run, including all games
in `--all`. A named model's own `call_budget` still applies.
To limit spending, supply an upper bound per call with `--call-micros` and
a total with `--spend-micros`, both in millionths of your currency. Companion
uses your estimates. Use `--call-micros 0` only for a free model.

## What one visit can do

| Game | Daily behavior |
| --- | --- |
| Native BRE | Play fresh economic years, pay upkeep and optionally buy one agricultural region each year for at most 5,000 gold while keeping at least 1,000. Use `--buy-region=false` to skip purchases. |
| SRE | Play fresh years with standard upkeep and feeding. Skip optional attacks and colonization. Stop on unfamiliar prompts or an unfinished year. |
| LORD and Usurper | Repeat solo forest or dungeon encounters while fights and health allow. Retreat can fail and defeat can cost gold. |
| The Realms | Explore unvisited safe adjacent hexes within the movement allowance. Specify the exact ruler ID if more than one is available. |
| Trade Wars | Survey unvisited neighboring sectors in an existing ship with a holographic scanner. Check for danger before flight. No commodity orders. |
| The PIT! | Play one trainee bout per invocation and deposit pocket gold when possible. Retreat counts as a loss. There is no daily fight counter. |
| Kitty Planets | Survey the simultaneous turn. Leave drafting and submission to the player. |
| Exultimate and unsupported workers | Report a blocked visit when possible. Exultimate needs separate registration permission. |

Daily play follows each game's remaining turns without a default timer or
turn cap. For example, `play --all --turns 10 --duration 5m` limits each
game to ten turns or combat choices and five minutes. Individual requests
still time out and each console encounter has a step limit.

A visit can end with turns left if the counter stalls, the board day changes,
health reaches the retreat threshold (`--retreat-hp`), safe moves run out
or a budget is exhausted. A normal limit is a pause. A failed
visit returns an error, and an unresolved write stops the batch. Inspect the
journal before playing again. No automatic character registration, messaging
or player attacks are authorized. For a single objective or explicit orders,
use the existing `play --game ID --character NAME` form.

## Reporting and follow-up

Companion saves private progress as it plays. After closing safely it submits
one [checkout](REPORT.md) per visit, split into parts if needed. Look for
**checkout verified**. Checkouts give the result, completed objective count,
turns remaining when known and recognized problems. An incident includes
the operation, expected outcome, observation and any matching prior dates.
Raw screens, character notes, strategy, balances and model conversations
stay out of the checkout. `--file=false` keeps the checkout local **and still
plays the game**. Reconcile unconfirmed delivery via `outbox` instead of
replaying turns.

Later visits check activity history for recurring issues and watch for
reported fixes during normal play. A SysOp can [collect and group
feedback](FEEDBACK.md) separately. Filing a report does not change game code,
deploy fixes, train a model or schedule another run.
