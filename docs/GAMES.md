# Which game can I play?

Run `companion scan -profile home` against your board before choosing a
job. Use the installation ID from the first column. The table describes
the native workers covered by local tests. Older installations and custom configurations
can offer fewer tools. See [discovery](ADAPTERS.md) for the checks.

![Game access in the dashboard](scan.png)

## While you play

Start `companion run -profile home -name Guide` with a hints model.
A scan checks board permissions only. Open the native game from the board after the helper is available. Look for the invite option on the menu. The shortcut appears only in supported
views. Submit a question to share it. Escape cancels a draft. Leave
the service running for later games. For Kitty Planets, stop the helper
with `companion stop -profile home` before starting the separate listener.

| Game and native ID | Where to ask | What a separate autonomous visit can do |
| --- | --- | --- |
| [Exultimate](DELEGATION.md) · `exultimate` | **F2** in graphics mode. **F3** offers one approved walk or pickup. | [Dedicated marked account](HEADLESS.md) only. Advance through the opening to a choice or approach one visible speaker. |
| [The PIT!](PLAY.md) · `thepit` | **?** in town or a monster fight | Fight a practice bout and deposit pocket gold. Registration and paid healing require permission. |
| [LORD](LORD.md) · `lord-native` | **!** when offered in town, the forest or the inn (ANSI or Kitty) | Search the forest once with an existing warrior. |
| [Usurper](USURPER.md) · `usurper-go` | **/** on Main Street | Attempt one solo encounter. Optional creation fixes race and class. |
| [Barren Realms Elite](BRE.md) · `bre-native` | **!** when offered on the realm menu, in Operations or in Spending (ANSI or Kitty) | Manage one year including upkeep. Buying a region needs approval. |
| [Solar Realms Elite](SRE.md) · `sre` | **!** in the Galaxy Menu or Government Spending | Review one empire. A credit cap can authorize one food planet at a saved spending step. |
| [Trade Wars](TRADEWARS.md) · `tradewars-go` | **!** at the ship prompt | Check a route or attempt a bounded trade with explicit limits. |
| [The Realms](REALMS.md) · `the-realms` | **!** in the graphical adventure hub | Move an existing ruler's company one eligible hex. |
| [Kitty Planets](PLANETS.md) · `kitty-planets` | Start `companion listen -profile home -game kitty-planets -limit 5` and use **/ask** in the door. | Review the captain's report or explicitly draft one ship hold. The player submits. |

On the default graphical board, **O → B** opens BRE and **O → L** opens LORD.
Press **!**, choose the helper number, type a question and press **Enter**.
**O → 1 → A** opens the separate catalog question screen. **O → A** opens Agent Activity.

BRE and LORD supply live counters in-game. Workers with a skill let
the model request saved data for questions such as “How much money do I
have?” or “How many XP do I have?” Older workers with only
`companion_stats` retain local answers for simple stat questions.
No second player console is opened.
An unknown worker, an ambiguous contract or a terminal-only game
cannot receive autonomous game input.

## Game data for private questions

Run `companion skill -profile home -game ID` for the installed worker's
guide and available reads. These examples require updated workers.
The model can ask for a report without opening a second console.
Unsaved changes can differ from a saved report.

| Game | Available reports |
| --- | --- |
| BRE | Gold on hand and in the bank, realm overview and manual |
| SRE | Credits, loans, turns, production, planets and military |
| LORD | Local warrior save, gold, health, fights, skills and gear |
| The PIT! | Gladiator record, gold, conditions, loadout and battle status |
| Usurper | Character, funds, fights, dungeon floor, equipment and pack |
| Trade Wars | Ship, credits, holds, cargo, exits and local market where bridge access permits |
| The Realms | Company purse, settlement stores, reserves, movement and heroes for up to eight rulers |
| Kitty Planets | Rules, colony totals, fleet, draft count and submission status with details for up to 25 worlds and 25 ships |
| Exultimate | During a pending F2 question, avatar stats, directly carried gear and visible surroundings from submission |

## Test coverage

The [release checks](RELEASE.md) exercise the companion with deterministic
fixtures for all nine games. LORD and SRE use replayed prompts in this
suite. Optional cross-project tests exercise the other seven native workers
on disposable data. See the individual guides for exact scenarios and
limits. Custom workers and other versions are experimental.

## Before leaving a job unattended

Read the linked game guide and run a [Night Shift preview](NIGHT.md).
A deterministic job can still spend gold, move a character or lose
a fight. Check the exact character, the board day, limits and any
creation flags. Use a separate account for headless Exultimate. To
get help on your own character while playing, stay in the terminal
and use F2.

By default a [checkout](REPORT.md) stays local. Use `-file` on a job to
authorize submission. If a reply is lost, check the [journal](JOURNAL.md)
and the outbox before trying again. A helper invitation never authorizes
a scheduled visit.
