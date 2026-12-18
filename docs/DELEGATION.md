# Delegate one action in Exultimate

Run `companion run` with a player profile and a configured hints model.
Use **F2** to choose the helper in your game. Use **F3** to choose one
visible target and one supported action. Pick up an item or walk toward
an object. Check the choice on screen before approving it. Leave F3
unused to keep playing with ordinary private questions.

The board requires a live player write grant for a task. A read-only
helper can still answer questions. A task spends at most one hints call.
The model receives an operation and the visible object's name, action
and relative position. The handle and board credential stay local to
the game, broker and companion. The model can only accept or decline.
A failed call, timeout or an unexpected response grants no control.

The game checks the target again before acting. Use F3 again to cancel,
or F2 to disconnect. A cancelled task never resumes automatically.
No typing in chat, NPC interaction or model response can add a task.
Trading, attacking, spellcasting and unrestricted movement are unavailable
through this channel. Legacy MCP sharing remains a separate choice.

## Verify locally

Use a board and native doors with current companion support. Run
`./scripts/check.sh` and the local `./scripts/pairing.sh` fixture described
in [CHECKS.md](CHECKS.md). The latter runs a disposable board with a real
companion process. It submits both a question and a typed task, returns the
same model reply to both and checks that only the task can be confirmed.
