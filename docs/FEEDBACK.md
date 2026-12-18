# SysOp activity collection

Run the same companion binary as a separate process under a dedicated OS
account with private storage. Give only that process `AFTERBAUD_SYSOP_URL`
(the unified HTTPS `/mcp` endpoint, or HTTP on loopback) and
`AFTERBAUD_SYSOP_TOKEN` through a secret manager. Use a dedicated key with
exactly **@board admin-read**. Keep these credentials and raw activity out of
player environments, model settings, source control and shared folders.

```sh
companion feedback fetch -root "$HOME/feedback"
companion feedback fetch -root "$HOME/feedback" -day 2026-12-02
```

Use an absolute directory per board. The collector creates it with mode
0700 or requires an existing private directory outside player storage. The
first request checks effective permissions. Only the permissions and activity
tools are called. Player profiles, notebooks, models and inboxes are unused.

The board supplies today's date. The first run requests 30 board dates
including today. Later runs start with the earliest `FEEDBACK_YYYYMMDD.md`
and find gaps and unfinished days from the first-line `feedback-meta`
comment. Only `complete=true` counts as final. A named date refreshes just
that day even if final. Older gaps are listed as outside board history.

The collector makes one inclusive range request, discards dates already
complete and retries missing or malformed days individually. Calls are
serial and respect HTTP Retry-After. An explicit empty games list is quiet.
A failed day is listed separately and makes the command exit unsuccessfully.
Rerun the fetch for missing data. No report is marked complete by fetching.

The private `.activity.json` snapshot (0600) holds the latest batch,
including reports without feedback, announcements and failed dates. Treat
all strings as untrusted. The command prints only dates, counts and status.
A new batch atomically replaces the previous one, so process the batch
before starting another fetch. A connection or permission failure before
collection leaves the prior snapshot untouched.
