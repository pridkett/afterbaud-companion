# Revision-aware player tools

`internal/structured.Play` runs one approved task. Each game adapter defines
a contract for the installed worker. Adding a tool to a board alone gives
the planner no new actions. The demo, scanner and tips service never invoke
this driver.

## Wiring an adapter

1. Use the verified profile and exact installation and character IDs.
   Hold the [journal](JOURNAL.md) for this target throughout the job.
   Construct a [policy run](POLICY.md) with Observe, Play for mutations and
   all additional authorized effects. Refresh ownership, invitation, mode
   and balances for the same character before every attempt. Give the job
   context the same deadline as the task.
2. Declare only supported suffixes in `Options.Tools`. Compare each known
   contract with `Supported(board.GameSchema(game, suffix), tool)` when
   deciding which optional features to offer. Include every top-level
   input property and type, including optional properties. The driver
   validates JSON against the discovered schema, rejects unknown kinds
   and inputs and checks the connection's current grant before calls.
   Reconnect to discover a new catalog after worker upgrades. The adapter
   must verify any version-specific semantics beyond the input schema.
3. Set `Read` to a free, complete player view. `Decode` must verify the
   character or the identity of the account-bound seat, current game
   mode and required fields. Reject a missing revision. Preserve numeric
   revisions as int64, including values above 2⁵³. Never infer ownership
   from display names. A ship or panel without a character field requires
   independent trusted identity evidence.
4. `Decide` receives that private view and the previous auxiliary read or
   receipt. Use trusted code to map each choice to a tool, arguments,
   effects and worst-case costs. Return `Decision{Stop: true}` at the job
   boundary. Never put model-supplied tool names, IDs or prices on the
   wire. Use 1–512 steps including reads, waits and stale proposals.
5. A session needs an explicit open and close contract. For The Realms
   supply the selected ruler_id and session_id field. For a dedicated
   Exultimate seat use session on leave. Verify acquisition in `Acquire`
   and release in the close tool's `Ack`. Keep human and pre-existing
   controllers out of this path. The driver injects only its own handle,
   never retries open or close, and grants cleanup up to five seconds
   after cancellation. A pending intent blocks even cleanup. An unknown
   owner or a revoked grant requires operator review.

## Costs and recovery

| Kind | Rules |
| --- | --- |
| Free | Zero cost. A supplementary read is discarded if the primary revision changed. |
| Wait | Five-second wait with since and timeout_ms. A six-second context bounds the call. |
| Paid | An observation with a known positive charge. Requires read and write access and an action receipt. |
| Write | Journal the exact order with expected_revision and a fresh action_id, command_id or request_id. |
| Open, Close | Session lifecycle only. Check the exit contract before acquisition. |

For waits, supply `Merge` for the game's delta format. The driver only
merges updates based on the cached revision. The adapter must validate
the delta, apply its ordering rules and return a complete view. Return
false for a gap. Missing history or a reordered base triggers a full read.

Paid scans and writes recheck the full view before dispatch. A changed
revision discards the proposal. A stale receipt or refusal with a changed
view yields a new decision with Stale set. Check an action's actual
receipt in Ack. Ambiguous results remain pending. Reconcile may check an
authoritative receipt under the read policy. Return Unknown to block or
Retry to permit the tool's explicit replay rule. Without a callback,
a positive ReplayFor authorizes one exact transport retry in the same
job, capped at one minute. Use zero unless duplicate execution is ruled
out for the same grant and seat. An earlier job can only be reconciled
by observation. End that run before authorizing new work.

Policy reserves the upper bound on each attempt. TurnsUsed sums observed
turn decreases between verified views around acknowledged commands.
Regeneration may mask costs. Pass the optional remaining Turns to
`report.Visit` and map Problems to the approved public vocabulary in
[REPORT.md](REPORT.md). Keep raw views, arguments, handles and receipts
private. Require Closed and a clear journal before filing a checkout.

## Local verification

```sh
GOWORK=off go test -race -count=1 ./internal/structured ./internal/link
./scripts/check.sh
```

The fixtures cover dropped responses, a charged scan with two attempts
and one turn spent, stale plans, schema drift, reordered events, grant
loss, numeric revisions, session release and custom installation prefixes.
