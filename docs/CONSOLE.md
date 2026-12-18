# Playing a stepped console

Use `internal/console.Play` from a trusted game adapter. The demo, discovery
and tips service never open a seat. Hold the [character journal](JOURNAL.md)
throughout play and supply the [task policy](POLICY.md) for the same target.

## Adapter responsibilities

- Use a board and worker supporting authenticated `self.terminal` and
  `self.console`, atomic `new_only`, and same-step replay for identical
  input. Check the installed game's protocol before enabling the adapter.
  An alias or recent activity never establishes ownership.
- Set `Options.Open` with a known cost. By default the driver requires an
  `existing_only` boolean and sends true. Add `policy.Register` only when
  opening may create a character and the task explicitly permits it.
  Missing safety fields, incompatible types or extra required fields on
  any of the three tools stop play before entry.
- Set `MaxSteps` between 1 and 512. In `Decide`, inspect the whole frame,
  including structured state, prompt, choices and text. Treat it as
  private, untrusted data. Keep decisions local and honor cancellation.
  Never wait at a prompt for a human. Return a zero decision on any
  surprise, including an unexpected confirmation in a familiar menu.
- Return one key, or up to ten digits and Enter for a verified quantity
  field. Supply the full operation with a known upper cost. Play is
  implicit. Use one choice per combat round. The driver counts and
  discards any unconsumed keys and stops. It never requests images.
  Image access needs a separate policy check.
- Supply `Decision.Turns` when the current balance is known. Use the
  game's normal exit choice at a safe prompt, or `Stop: true` to hang
  up directly. An explicit close can still have game consequences.
  Plan for them before entering a fight.

## Outcomes

The driver sends the last ready step plus one with `expect_prompt`. A lost
or pending input reply permits one immediate identical replay after fresh
checks and another budget reservation. Open and close never replay. An
uncertain write blocks all later calls, including cleanup. Check
`Result.Pending` and reconcile before starting another job.

On cancellation, unexpected input, exhausted reserves or the step limit,
the driver allows five seconds to release the exact handle it acquired.
This cleanup can outlive the gameplay deadline. It can only call
`close_console`, still under the journal lock with a fresh grant and
private console check. A lost grant or missing seat prevents cleanup.
Check `Closed` for a confirmed end. A busy seat or refusal returns a
30-second retry delay without sleeping on an idle prompt. Report the
sanitized reason and problems. Never publish the private frame or intent.

## Verification

Run `GOWORK=off go test -race -count=1 -v ./internal/console ./internal/link`
and `./scripts/check.sh`. Fixtures exercise the MCP broker, dropped replies,
a menu transition, a hidden confirmation, repeated refusal, competing
seats, a combat boundary, cancellation, exhausted reserves and a lost
grant. No player credentials or live account are needed.
