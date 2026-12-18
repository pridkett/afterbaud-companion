# Delegated task policy

`internal/policy` guards a single approved task for one board, player,
installation and character. The tips service and listener still have no
gameplay dispatcher. The gate is for adapters implementing shared and
autonomous play.

## Wiring an adapter

1. Build a `policy.Task` from the player's approval. Supply the local
   profile's allowed actions separately to `policy.New`. The run keeps the
   intersection and starts the clock immediately. Tips cannot start a run.
2. Supply a refresh function that calls `Board.RefreshGrant` for the exact
   installation and checks the current character, game mode, task or
   invitation, and balances. The board call revalidates both identities,
   installation prefix and current permissions against discovery. Refuse
   stale revisions or lost ownership in the adapter. A new grant cannot
   expand an existing connection's rights.
3. Map each legal choice to a specific operation, arguments, cost bound
   and send function in trusted code. Names, mail, tools, transcripts and
   model output carry no authority. A planner can select a candidate by
   index. Never decode an operation or an allowance from its answer.
4. Call `run.Dispatch(ctx, op, send)` once per attempt. Honor the provided
   context in both refresh and send. Dispatch rejects concurrent proposals.
   Return to the caller on a refusal or uncertain outcome. Reconcile any
   pending write before attempting more work. The game still checks the
   final action and revision.

## Effects and limits

Include every effect. For example, opening a console that may create a
character needs `Play | Register`. Public speech, PvP, gifts and purchases
each need their own flag alongside play. Images require separate approval.
Reset, retirement and account deletion have no operation. A scan with a
turn, health or resource charge requires play and board write access even
when classified as observation.

A cost is unknown by default. Set `Known` only for verified upper bounds.
Check worst-case health and resource losses against fresh balances. Missing
required balances stop dispatch. Set a positive duration. Zero turns, calls
or spend permit zero consumption of that budget. Free operations can still
run within the deadline.

Wrap each model request separately as `Infer`. Reserve the maximum price
in millionths of the task currency, including input and output. A local
free model can use a known zero price. If pricing or a bound is unavailable,
leave cost unknown. The gate performs no provider price lookup. Task limits
and the [model profile call limit](MODELS.md) both apply. Failed attempts
consume their reservations. A run's counters live in memory.

## Verification

Run `GOWORK=off go test -race -count=1 ./internal/policy ./internal/link`.
The loopback test sends hostile game text to a fictional planner that
selects a forbidden purchase. It permits one approved practice action
and refuses further writes after the board changes the grant or identity.
