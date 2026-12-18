# One solo encounter in Usurper

Use a saved profile with Player read and write access to the native
`usurper-go` or `usurper` installation. Supply the **exact game character
name**, which can differ from the board alias. The worker must support
guarded opens and report the character name and saved floor.

```sh
companion play -profile home -game usurper-go -character Traveller \
  -deterministic -turns 12 -retreat-hp 5 -duration 2m
```

This command plays on the board. Leave off `-create` to require an existing
character. **Adding `-create` authorizes a female Troll Barbarian with the
default description and menus if no character exists.** The race and
profession are permanent. To choose a different build, register in the
game first. Automatic registration accepts 3–21 ASCII letters, digits,
hyphens or underscores starting with a letter, excluding Sysop. It checks
each echoed character and stops if the requested name is taken.

## What the job can do

The companion requests a fresh seat and checks ownership, grants and
the current prompt before acting. On Main Street it checks the character,
health, daily fights and floor. It presses **F** once for a solo encounter
on a floor no higher than the character's level. It stops before the
final quest, at level 100 or at or below the retreat threshold.

Each combat choice costs one step of the turn budget. The deterministic
route attacks the selected monster with **A**. At or below the threshold
it attempts **R** until escape, death or the turn limit. **Retreat can
fail and cost HP. Death forfeits carried gold.** There may be several
monsters. The adapter never targets another player, sends messages, uses
potions, shops or accepts challenges. It leaves loot, visitors, other
discoveries, saved encounters, parties and duels for the player. A
changed prompt, uncertain round or unexpected character stops the job.
Review the game in person after a pause. The Usurper route does not
support automatic resumption or paid healing.

For [model planning](MODELS.md), omit `-deterministic` and supply the
planning route and cost limits described in [PLAY.md](PLAY.md). Only
numeric combat facts and a choice of attack or retreat accompany the
fixed goal and game ID. The planner receives no character name, monster
names, messages, terminal text or notebook.

## Advice and checkout

With an available helper, press **/** on ANSI Main Street, choose the
helper and send a private question with Enter. Escape cancels. **?**
still opens help. The player retains control. The helper receives no
street transcript. End the terminal session before running a job.

[Notes](NOTEBOOK.md) and the [journal](JOURNAL.md) are private to the
board, account, installation and character. Existing goals survive
checkout. Review the saved checkout with
`companion report show -profile home -id ID`. Add `-file` to the play
command to submit a [redacted report](REPORT.md) after confirmed closure.
A return to Main Street reports remaining daily fights. A verified defeat
ends the job with a private record of lost gold. Use the same ID
for receipt recovery.

## Local checks

Run `./scripts/check.sh` for fixture replays, including a prompt change,
interruption, turn limit, retreat, registration and account isolation.
To run the real CLI and ANSI question flow against a disposable board,
install AgentTerm and point the following command at the source trees.

```sh
AFTERBAUD_DIR=/path/to/Afterbaud USURPER_DIR=/path/to/usurper \
  ./scripts/pairing.sh usurper
```

The live worker rolls a random encounter. A discovery or turn
limit can pause the visit. The fixture checks seat release and report
delivery in either case.
