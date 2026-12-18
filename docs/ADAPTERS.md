# Discovering custom and legacy games

Use `companion scan` before pairing and `companion scan -profile home`
afterward. A profile restricts which authorized installations can run.
Discovery reads permissions, installations and the paginated tool list.
It never opens a seat, calls a game or sends anything to a model.

```text
summit  game_summit.  read,write  advice=board solo=thepit sharing=no reporting=yes
dos  terminal only  advice=no solo=no sharing=no reporting=no  Legacy
```

Use the **first column** with `init -games`, `play -game` or `listen -game`.
In this example, `summit` uses the [PIT! job](PLAY.md). Its grants, journal,
notes and checkout all belong to `summit`. A display name or prefix never
selects a job.

| Indicator | What the current client can do |
| --- | --- |
| `advice=board` | Register a private helper with a Player read grant and the board's four version 1 tools. An invitation is still required. |
| `advice=listen(...)` | Answer submitted questions through a compatible worker with read and write access. A plus sign means both advice paths are available. |
| `solo=...` | A compiled adapter recognizes this installation and the board advertises seat and activity tools. The job still verifies ownership, limits and the live game state. |
| `sharing=F3-if-offered` | The board accepts [typed tasks](DELEGATION.md) and the game advertises Exultimate advice tools. Check for F3 in the live game. |
| `sharing=no` | Shared tasks are unavailable. A tips invitation grants no gameplay control. |
| `reporting=yes` | The board offers activity and checkout tools with a player write grant. Filing still requires approval and available quota. |

## Ask without launching a game

1. Select a granted installation showing `advice=board` and configure the
   [hints model](MODELS.md). For this example, pair with
   `companion init -profile home -headless -games summit`.
2. Start `companion run -profile home -name Guide`.
3. On boards offering **Door games → A**, choose Guide and send a private
   question. Enter on an empty line cancels. You can ask about a legacy
   game by naming it in your question.

The board sends the question without launching the door or sending a
screen, scene or controls. The selected worker can publish its own game guide. Its model can request [approved player reads](MODELS.md)
for the selected installation, including saved BRE balances. Older boards may offer only
in-game invitations. `terminal_only` entries require board read access
to discover and cannot be selected for a helper or job.

## Publishing a game skill

Register a read-only, zero-argument player MCP tool called
`companion_skill` in the game's normal worker. Return structured JSON.
Use the local tool names. Afterbaud adds the installation prefix.

```json
{
  "version": 1,
  "title": "Star Pilot",
  "instructions": "Advise the pilot. Use get_fuel before planning a route. Allow enough fuel for the return trip. Each jump consumes two liters.",
  "tools": ["get_fuel"]
}
```

Register `get_fuel` in the same catalog with a useful description, an
empty object input and `readOnlyHint: true`. For Go workers,
`doormcp.AddTool` with `write=false` and `struct{}` input sets those
properties. Resolve the player from the authenticated caller and return
a small structured object such as `{"liters": 12}`. Test with a read-only
grant, an occupied seat, a missing character and a second account.

- The title (96 bytes) and instructions (4096 bytes) are static references
  for the model. Include terminology, units, relevant rules and how to
  choose a tool. Keep player data out of both fields and tool descriptions.
- List up to 16 distinct player reads with lowercase snake_case names
  (64 bytes) and descriptions (512 bytes). Unknown or incompatible entries
  are skipped. A game can publish instructions alone.
- Each listed tool explicitly permits sending its result to the player's
  model. Return only the facts needed, within 16 KiB. Exclude account
  keys, secrets, messages, admin state and hidden information. Label
  saved values and partial results. Reads must work without acquiring a
  play lease, entering menus, advancing time or spending resources.
- Install the worker and grant player read access. Include the installation
  in the player's profile, reconnect and run
  `companion skill -profile home -game star-pilot`. This prints the guide
  and eligible tools without reading the player's save or invoking a model.

Companion discovers skills on demand through the board catalog. A new
game can answer private board questions without a Companion release.
In-game invitation UI and autonomous play are separate capabilities.

## Adding a console adapter

Start with this minimal unsupported fixture. The permission response
binds a prefix to an installation. The listing is descriptive.

```json
{
  "afterbaud_get_permissions": {
    "board_id": "demo", "account_id": "player",
    "games": [{"id": "summit", "prefix": "game_summit.", "permissions": ["read", "write"]}]
  },
  "afterbaud_list_games": {
    "games": [{"id": "summit", "prefix": "game_summit."}],
    "terminal_only": [{"id": "dos", "name": "Legacy"}]
  },
  "tools": [{"name": "game_summit.open_console", "inputSchema": {"type": "object"}}]
}
```

The lone tool leaves `solo=no`. An empty tool list signals a potentially
unavailable worker. Reconnect after worker or grant changes.

- Implement a bounded decision function in `internal/shift` and register
  its canonical ID. Require a unique pair of game-specific named steps in
  `signatures`. Each step requires a string session, an integer step and
  optional boolean compact. These markers are inspected locally.
- Use the same `console.Supported` checks for scan and job selection.
  Opening requires `new_only` and `existing_only`. Input requires session,
  step, keys and `expect_prompt`. Closing must accept the session.
  Reject ambiguous matches, unknown required fields and unsupported
  options before acquiring a seat. Never probe with a key sequence.
- Check the exact character and prompt, state, costs and choices at each
  step. Stop on an unknown prompt. Use the existing policy, journal and
  private seat checks. Keep original installation IDs throughout.
- For [structured tools](STRUCTURED.md), register the job's read-only
  schema check with `shift.RegisterSolo`. Validate every action against
  the same contract in the job. Avoid inferring a charge or write policy
  from the tool name.
- Add a fixture with changed field types, missing controls and overlapping
  signatures. Assert zero game calls on discovery and unsupported jobs.
  [TestCatalogContracts](../internal/cli/catalog_test.go) supplies a
  runnable paginated server. [TestAutonomousShiftRenamed](../testdata/board/shift_test.go)
  runs a renamed worker against a disposable Afterbaud board.

```sh
GOWORK=off go test -count=1 ./internal/cli ./internal/link ./internal/shift
./scripts/check.sh
AFTERBAUD_DIR=../Renegade THEPIT_DIR=../thepit ./scripts/shift.sh
```
