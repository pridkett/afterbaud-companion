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

## Build daily feedback offline

After each fetch, run the following command as the SysOp. Building requires
no credentials and makes no board or model requests.

```sh
companion feedback build -root "$HOME/feedback"
```

Each successful date produces a private `FEEDBACK_YYYYMMDD.md` in the same
directory. The builder checks the temporary file before replacing that
day's output. Run just one fetch or build at a time. Keep operator notes
separate because a refresh replaces the whole file. The first-line
`feedback-meta` comment uses board dates and the original UTC pull time.
Today stays partial until a later fetch covers it on a subsequent board day.

The first automatic batch skips quiet dates before activity begins.
If an earlier failure would disappear from coverage, build stops before
writing. Retry the fetch. Other failed days remain gaps and cause a
nonzero exit after successful days are written. An explicit single-day
fetch also supports rebuilding a quiet day.

Keep the generated Markdown and its `feedback-item` comments together.
They reserve item numbers across the board, including when priority
changes or an issue disappears. Earlier reports count only when recorded
by this builder. It cannot infer identities from hand-written lists.
A possible regression requires reports on both sides of a dated notice
mentioning the game, symptom and a fix. Review the match before acting.

The strongest evidence comes from [standard checkouts](REPORT.md).
Issues match by game, tool, action, expected result and observed error.
Counts reflect unique player identifiers per game and issue. Balance
counts reflect reports, including repeat checkouts. Free prose uses a
limited set of symptom and difficulty phrases. Different phrasings may
split a problem or merge similar ones. Unrecognized feedback appears as
a private review item. Unknown game IDs are masked. Raw player text,
credentials and suggested instructions do not enter the Markdown.
Check unfamiliar findings against the private snapshot before the next
fetch replaces it. The builder never publishes changes or announcements.

## Local checks

```sh
./scripts/check.sh
GOWORK=off go test -count=1 ./internal/feedback
AFTERBAUD_DIR=/path/to/afterbaud ./scripts/pairing.sh feedback
```

Optionally export `PENDING_DAYS` with the absolute path to the SysOp
workflow's `scripts/pending_days.py` before these checks. Python 3 then
verifies the overlapping fixture and the two-player loopback board both
leave just the current board day pending.
