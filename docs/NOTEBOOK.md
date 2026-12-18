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
GOWORK=off go test -count=1 -v ./internal/notebook ./cmd/companion
GOWORK=off go test -race ./internal/notebook
./scripts/check.sh
```
