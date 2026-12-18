# Reviewing interrupted game actions

Use the saved profile, installation ID and exact character name. For example,

```sh
companion journal -profile home -game pit -character Fir
```

Run this offline after the writer exits. The command shows recent outcomes,
UTC times and short request digests. A pending timestamp means the last
operation may have taken effect. Compare the time with authoritative game
activity. Leave the journal intact and stop playing through the companion
until the adapter can reconcile the operation. This command never connects,
retries, clears pending work or closes a seat. An active writer returns busy.
The demo and tips listeners perform no delegated gameplay.

## Adapter contract

1. After verifying board and account identity, open `journal.Open(run.Target())`
   for the entire session. Defer `Close`. The lock covers one board, account,
   installation and character under one local configuration directory.
   Other machines and manual players still require board-side arbitration.
2. Call `j.Recover(ctx, check, send)` before any fresh write. It does
   nothing when clear. Otherwise `check` receives the private original
   intent. Look up an authoritative receipt or game state without mutating
   it. Return `Applied` for a verified success, `Rejected` for a definitive
   refusal, or `Stale` for a confirmed revision rejection. A changed
   revision, idle prompt or matching alias alone proves none of these.
3. Return `Retry` only after confirming the installed version still
   guarantees replay, the request is within its replay window and the
   session still belongs to this client. Check the pending time with
   `j.Status()`. Recovery makes at most one send per call, using the
   original tool and argument string. `Never` disables replay even when
   the check requests it. Unknown ownership or outcome requires `Unknown`.
4. Construct a fresh `journal.Intent` in trusted code. Supply the tool
   name and exact JSON object string in `Args`. Default to `Never`,
   including opening or closing a seat. Select `Console` only for a
   documented retry with identical `session`, positive `step`, `keys` and
   all options. Use `Structured` only for a documented retry with the
   same `action_id`, `command_id` or `request_id` and all arguments.
   Call `j.Dispatch(ctx, intent, send)`.
5. In both paths, `send` must wrap **one** attempt in the
   [policy gate](POLICY.md) for this target. Recheck grants, limits and
   ownership before sending exactly the supplied request. Never close a
   human's or another client's seat. Return a definitive outcome with
   nil error only if it settles the original action. A policy refusal
   before an initial send proves non-execution. A refusal before a retry
   leaves the original outcome unknown. No raw callback error is logged.
6. On `ErrStale`, discard the plan, refresh the visible state and choose
   a new action with a fresh ID. Stop on `ErrRejected` or `ErrPending`.
   Unknown responses and callback errors keep the intent pending and
   block new writes. Storage failures disable this writer. Reopen and
   reconcile before continuing. Never resume an old policy budget on
   the strength of the journal.

## Storage

On macOS and Linux the private profile directory contains a hashed
`journal-*` directory (0700). The writer locks the directory, syncs a 0600
staging file, renames it over `actions.v1` and syncs the directory before
sending. Acknowledgement replaces the pending intent with a timestamp,
outcome and SHA-256 digest using the same procedure. The next open discards
abandoned staging data and checks the published checksum and identity.

Only one unresolved intent (up to 32 KiB of arguments) and the latest 32
receipts remain. An unresolved intent never ages into permission to write.
Files are plaintext. Pass only necessary game arguments. Never pass board
or model credentials, authorization headers, private messages or raw
responses. The parser rejects common credential fields and duplicate keys.
It cannot recognize arbitrary secrets disguised as gameplay data.

## Verification

```sh
GOWORK=off go test -count=1 -v ./internal/journal
GOWORK=off go test -race -count=1 ./internal/journal ./cmd/companion
./scripts/check.sh
```

The loopback fixture kills a client subprocess with SIGKILL before sending,
after a committed request loses its reply and after acknowledgement
before saving the receipt. Both console and structured tests require one
charge, exact replay, one saved receipt and no further send on reopening.
Separate tests cover blocked close attempts, stale plans, storage failure,
privacy, bounded retention and contention. Live game adapters must still
verify each door's ownership and deduplication rules.
