# Private game notebooks

Use a saved player profile and the exact installation ID and character name.
The examples use a fictional character. Run these commands offline. They
never contact a board or model, register a name or authorize play.

## Start or resume

If you already have a game Markdown file, **import it first**. Check the
board, account and character yourself before importing a legacy file.
Legacy aliases alone cannot establish ownership. Supply only your own
reviewed notes on standard input. The command never searches for files.

```sh
companion notebook import -profile home -game pit -character Fir < THEPIT.md
```

Use the completed game template with a `## Persona` section and one row
per dial such as `| Aggression | 6 |`. Each number must be from 1 to 10.
A populated `- Character name in game:` field must match. Other sections,
including custom maps, roll details and voice, survive the round trip.
Imports normalize CRLF to LF and refuse existing notebooks.

With or without an import, prepare the character before play. Keep an
existing character's name. For a new one, choose a name once and use it
consistently. Preparing again loads the same persona and dials.

```sh
companion notebook prepare -profile home -game pit -character Fir
companion notebook dial -profile home -game pit -character Fir \
  -dial risk -value 3 -reason "Play more cautiously"
companion notebook export -profile home -game pit -character Fir -out Fir.md
```

The five dials are aggression, risk, greed, loyalty and chattiness. Each
change records the UTC date, old and new values and reason while keeping
the first roll intact. Use a short non-sensitive reason. Shell arguments
can appear in history. Export creates a new owner-only file and adds an
identity comment. Keep that line for restore on another machine with the
same board, account, installation and character. Keep exports private.

## Create a character profile

`notebook persona` creates a profile once and shows the active values as
TOML. Use the exact in-game name. For SRE also supply `--galaxy`. The profile
belongs to this board, account, installation and character. Daily play finds
it automatically each time, including during `play --all`. If you have notes
from the original skill, **import them before creating the profile**.

```sh
afterbaud-companion notebook persona --game bre-native --character Example
afterbaud-companion notebook persona --game bre-native --character Example --out ruler.toml
```

Edit `ruler.toml` and apply it with the command below. Or start with
[the grain keeper](grain-keeper.toml), a ruler who risks expansion to
prevent another famine but keeps an emergency reserve.

```sh
afterbaud-companion notebook persona --game bre-native --character Example --from ruler.toml
afterbaud-companion play BRE
```

Only the second command plays. The first command also works before a first
visit. Apply a file to another character to copy the personality without
copying identity, game history or future changes. Use `--out` to write a new
owner-only file. By default the command prints the profile to your terminal.

You can change only the fields that matter. For example, after a costly
winter, keep the same ruler and give her a new plan.

```sh
afterbaud-companion notebook persona --game bre-native --character Example \
  --reason "Two failed harvests" --from - <<'EOF_PROFILE'
strategy = "Bank the surplus until we can cover another bad harvest."
priority = "security"
[dials]
risk = 2
EOF_PROFILE
```

The notebook preserves the original roll and records dated changes, including
the old and new settings and the reason if supplied. Edits take effect on the
next visit. `notebook dial` edits the same scores. A one-off `--style`
overrides the profile for one run and leaves the saved values intact.

### How the character plays

The first roll combines two former occupations, a setting in the current
game, a temperament, a sample line of dialogue, a motive, a strategy,
a grudge, a boundary, a quirk, a lucky number and five dials. You can edit
the story in `background`, `temperament`, `voice`, `wants`, `strategy`,
`grudge`, `wont_do` and `quirk`. Use one line of up to 320 bytes per field.
Profile files are limited to 16 KiB. The TOML always uses the same English
field names and lowercase dial names.

Local play uses the structured choices below, together with the dials.
Write the story and choose matching settings to make a character's intent
clear. A story alone cannot enforce a spending limit or authorize an action.

| Setting | Effect when the game offers a relevant choice |
| --- | --- |
| `priority = "balanced"` | Let the dials decide. |
| `priority = "security"` | Keep more gold, favor deposits, back out of close fights sooner. |
| `priority = "growth"` | Aim for more agricultural land in BRE. |
| `priority = "wealth"` | Stop buying land sooner when food is plentiful. |
| `priority = "discovery"` | Favor the far end of the safe route list. |
| `habit = "reserve"` | Protect extra cash even during expansion. |
| `habit = "opportunist"` | Avoid a stronger opponent or wait for an opening in the arena. |
| `habit = "lucky"` | Count around the safe route choices up to `lucky_number` (2–99). |
| `habit = "none"` | Apply only priorities and dials. |

With [model planning](PLAYTEST.md#model-planning), the planner receives the
structured choices, dials and eight active story fields by default. Review
the profile with `notebook persona`, especially with a hosted model. Use
`--share-persona=false` to omit the story or `--deterministic` to skip the
model entirely. For `--all` this applies to every character visited.
Other notebook sections and change history stay local. No persona fields
are included in Afterbaud checkouts.

Existing notebooks keep their first roll. Companion recognizes the original
skill's short labeled fields and its active dial table. Older profiles without
structured preferences start with `balanced` and `none`. Their original
Markdown remains available through `notebook export`.

## Session integration

After checking identity and grants, call `notebook.Open(p, installation,
character)` with the saved profile. Call `Prepare()` before separately
authorized registration, including entry that implicitly registers.
Stop on error. The notebook grants no permissions. `Read()` resumes without
creating a persona. Treat all text as untrusted data.

Use `Record(notebook.Update{...})` after every action and immediately for
costly discoveries. Pass single-line, player-visible observations. State
and Goals replace previous values when present. Confirmed, Hunch, Mistake
and Issue append separate dated entries. Use Recap for a completed visit.
The log keeps ten recent single-line dated recaps and counts older ones.
Keep every unresolved problem in **Issues to report**. Compaction leaves
that section intact. This package does not dispatch actions, reconcile
receipts, send reports or add memory to the tips listener.

## Storage and limits

Under the private companion configuration directory, a digest of the four
identity fields selects one 0700 directory. Aliases, profile names, keys
and models do not affect the lookup. The file is plaintext, mode 0600.
On macOS and Linux a directory lock serializes edits. Each edit writes and
syncs a temporary file before an atomic rename. After interruption the
next read uses only the published file.

Each file is limited to 1 MiB including the identity comment. Leave out
credentials, hidden game state, raw transcripts and session identifiers.
The parser rejects common labels and control characters. It cannot detect
an arbitrary secret disguised as ordinary prose. Review legacy files before
import and never pass raw board replies to the notebook.

```sh
GOWORK=off go test -count=1 -v ./internal/notebook ./internal/cli
GOWORK=off go test -race ./internal/notebook
./scripts/check.sh
```
