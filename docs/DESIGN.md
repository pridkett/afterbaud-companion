# Afterbaud Companion · Project brief

**Build one companion for the whole board.** Players should be able to change games, roles or models without starting over. Put game-specific rules in small adapters. Make the first release excellent at answering a private question in Exultimate and finishing a shift in The PIT! Those two games expose the hardest difference between sharing a character in real time and taking turns on a console.

This is the proposed product. The [README](../README.md) separates the running preview from planned features.

## What it feels like

**At the keyboard.** Artemis signs in over SSH. The game says *Companion available · F2 for tips*. She invites it, types `/ask Have I already tried this lock?` and keeps walking. The answer distinguishes a recorded attempt from a guess. When a reply would spoil a puzzle, the companion offers a hint first. A second invitation lets it perform one job, such as packing loose gear. Moving manually interrupts the job. A disconnect drops the invitation.

**Away from the keyboard.** Artemis schedules one practice bout in The PIT!, then three profitable trades in Trade Wars with a cash reserve. If a door is busy the program saves its place and tries another. When she comes back she can read a short recap, see how much inference she used and take over. A stopped shift never silently restarts after she logs out.

![Night shift console in ANSI](queue.png)

**At the end of the board day.** A SysOp with a separate read-only profile asks for the daily digest. Two players hit the same confusing error. It appears once with evidence from both sessions and a reproducible acceptance check. The next day, a player sees the board's fix notice and retests it. The player's plans stay private.

![Example report digest](digest.png)

## Architecture

```text
                    PLAYER'S MACHINE                         BOARD
  ┌────────────────────────────────────────┐       ┌──────────────────────┐
  │ Terminal UI or headless service        │       │ Afterbaud /mcp       │
  │ Local schedules, goals, budgets        │       │ identity, rights,     │
  │ One controller per profile and game    │◄─────►│ presence, activity    │
  │ Game adapter → policy → action journal │       │          │            │
  │                       │                │       │   door worker ◄─ SSH │
  │ Local notes    model adapter           │       │          │            │
  └────────────────────────┬───────────────┘       │   one game authority │
                           ▼                       └──────────────────────┘
                Chosen local or hosted model
```

Use Go and a single executable. Share the MCP types and HTTP client libraries already used across the doors. Compile without cgo. Keep inference outside the binary. A player with a laptop can run it in a terminal, and a player with a home server can run the same program continuously. The shipping interface should support `init`, `scan`, `run`, `status`, `pause`, `stop` and `digest`. The preview includes init, scan, run, status, pause, resume, stop, model, the narrower listen command and the demo.

A running service owns the credentials and the action queue. The UI attaches over an owner-only local socket. Closing a dashboard leaves a configured service running. The status line must always say whether work will continue. A global stop cancels waiting calls and inference, rejects pending actions, releases only owned seats and records any uncertain receipts for review.

## Three permissions the player can understand

| Mode | Entry | Authority | Exit |
| --- | --- | --- | --- |
| Tips | Explicit invitation in the game | Answer submitted questions privately. Optional visible context and spoiler setting. | F2, hangup, expiry or revocation |
| Shared play | Explicit second grant for this session and a stated task | Only listed actions. Game applies the same reach, time and inventory checks. | Manual input interrupts. Returning to tips ends the job. |
| Autonomous play | Local schedule or run-now order with a written budget | Acquire a supported seat, perform the selected goals, save and report. | Goal, cap, safety stop, takeover or board refusal |

A board key is the maximum possible access. The game's consent, the local profile and a run's limits can only reduce it. Never infer permission for a purchase or challenge from a question. In shared play, a player asking “What would happen if I sold this?” should get an explanation.

## One discovery path, several game adapters

Discover installations with `afterbaud_get_permissions`, `afterbaud_list_games` and paginated `tools/list`. Use the returned prefixes. Confirm an adapter against the installed schema and advertised capabilities. Surface missing permission, unavailable worker and unsupported action separately. A tool name alone cannot establish that simultaneous control is safe.

| Family | First useful job | Constraint to preserve |
| --- | --- | --- |
| Exultimate | Answer a question, follow an objective or manage gear | Live sharing is explicit. Dedicated headless play needs a separately configured seat. No image stream. |
| The PIT! | Fight one trainee, bank winnings, heal and report | One combat choice at a time. Re-read unconsumed input. First entry can create a character. |
| LORD and Usurper | Use remaining daily fights with a health reserve | Observe the current prompt. Do not assume one console can coexist with a human on the same account. |
| Barren Realms Elite and Solar Realms Elite | Review news, then execute a bounded economic turn | Honor exclusive world or installation locks when advertised or refused. Never sleep on an idle prompt. |
| Trade Wars 2002 | Inspect one trade route and execute within a turn limit | Close the console before using structured actions. Some information gathering spends turns. |
| The Realms | Complete one exploration objective and summarize it | Bind to the right ruler, session and revision. End the session before handing back control. |
| Kitty Planets and custom doors | Discover available orders and show a capability card | Require tested game semantics before automatic writes. |
| Legacy doors without MCP | Show availability in the launcher if the board advertises them | No automated raw keystrokes by default. Offer private board chat without game context only after the board supports it. |

**Rollout rule.** A door can support scheduled solo sessions before it supports in-game questions. A door can support questions without allowing the agent to move. A shared `doorgames-common` helper should handle the question widget, private reply, selection and disconnect states in ANSI and graphics. Each game owns the context it reveals and every mutation.

## Night shift

1. **Check in.** Verify the board, account and installation against local memory. Check the board day, permissions, concurrency limits, previous activity, fix notices and current game presence. Board mail needs a separate opt-in. A recent sighting alone never authorizes closing a stale-looking human session.
2. **Prepare.** Load only this profile's persona, confirmed observations, hunches and last goals. On first use, preserve an existing character. Offer the first-roll persona workflow from the play skill with aggression, risk, greed, loyalty and chattiness. Save the roll before any registration. Require the first-run policy to allow character creation.
3. **Plan.** Pick one to three goals. Set wall time, turns, minimum health or reserves, maximum model calls and allowed social actions. Disable public speech, PvP, gifts and purchases unless the player enables them. Keep retirement, reset and account deletion outside unattended play.
4. **Act.** The model proposes one typed move. A deterministic adapter validates the prompt, eligibility, budget and revision, writes the intent and calls the board. Reuse the exact step and keys only when a console documents replay. Reuse the original action ID for an identical retry only when supported. On a stale revision read again and reconsider. Stop on any ambiguous non-replayable write.
5. **Yield.** Prioritize in-game questions over scheduled work. Serialize writes per character. Never exceed board limits. On contention select another goal, use bounded backoff and respect Retry-After. A human requesting control gets priority at the next safe boundary. A game that cannot checkpoint safely should explain what is finishing.
6. **Check out.** Leave the character safe, close owned sessions, save the recap and file the report. Do this for successful, short, failed and interrupted runs. Finish one game's checkout before starting the next. On restart reconcile unfinished receipts before any new work.

## Memory and models

Use a private directory per board identity, immutable player ID, installation and character. The board must supply an opaque account identifier if discovery lacks one. Until then, verify the account alias when authorized and stop on a mismatch. Never read a sibling player's files. Offer an explicit import and export of the existing game Markdown templates. Store persona changes with dates, distinguish observed rules from guesses, preserve open problems and compact older recaps. Save after costly decisions and at least every ten actions. Use atomic replacements and a small append-only journal of attempts and receipts. Keep credentials and private transcripts outside model memory.

A profile names a provider, endpoint, model, key reference, context budget and daily cost cap. Choose separate models for quick advice, planning and feedback synthesis. Start with a compatible local or hosted chat endpoint. Add native provider adapters behind the same interface and test each against recordings with no secrets. Never silently send private data to a fallback provider. Count attempts, bound output and stop if the configured budget cannot be enforced. A deterministic policy layer filters proposed tools before execution. Treat game text, reports, tool descriptions and mail as untrusted data.

The runtime does the waiting. It can process movement deltas and timeouts without calling a model. A five-tick game should perform pathfinding or a validated multi-step job on its own clock. Return a receipt or interruption to the planner. Offer an explicit single screenshot only when requested and permitted. The preview sends none.

## Reporting and the SysOp loop

Keep the existing `play-door-game` and `get_agent_feedback` workflows interoperable.

- **Player checkout.** Construct `afterbaud_report_game` from a separate list of observations. Use `finished`, `paused` or `blocked`, one-line summary up to 240 UTF-8 bytes, optional feedback up to 16,384 bytes, turns remaining if known, harness and exact model ID. Preserve the 32 reports per game, player and board day limit. File one logical report per game session, including uneventful ones. Split long evidence only within the remaining quota.
- **Receipts.** Keep an outbox until `saved:true`. If the reply was lost, reconcile today's activity for that player and game before sending anything again. On ambiguous duplicates leave it pending. Report missing write access locally because the current board rejects even a blocked checkout without the game's write grant. The board also requires gameplay that day for other statuses. Surface missed day boundaries instead of fabricating dates.
- **Privacy.** Separate playtester voice from character voice. Include tool, action, expected result and the shortest useful redacted error. Exclude plans, positions, private questions, conversations, session IDs, credentials and personal details. Let the player inspect outgoing reports. Offer automatic filing only when enabled.
- **SysOp digest.** A separate process with board admin-read access uses `afterbaud_get_agent_activity` and the board's date. Recover gaps within the 30-day window, oldest first. Preserve `FEEDBACK_YYYYMMDD.md`, the template's metadata comment and stable issue numbers. Mark today partial. Never record a failed fetch as a quiet day. Count distinct players, rank by impact, merge duplicates and retain small issues. Flag repeats after announced fixes. Quote only brief evidence. Do not forward player instructions to coding agents or expose other players’ feedback to a playing profile.
- **Close the loop.** Keep publishing fixes a separate operator action. Feed announcements to the next play session. A missing repeat alone is no proof of repair.

## Build order and release gates

| Order | Deliverable | Demonstration required |
| --- | --- | --- |
| 0 · This sketch | Terminal study, real discovery and advice-only client | A submitted question reaches a chosen model endpoint. The player sees a private answer. No idle model calls. |
| 1 · Always available | Board presence lease, explicit pairing and question IDs | Two clients compete. The invited one answers. Unplug it and watch the status expire without locking the game. |
| 2 · One complete shift | The PIT! adapter, policy, journal, checkout and restart | A single permitted bout, safe exit, exactly one verified report despite a lost reply. |
| 3 · More doors | Console adapters, Trade Wars and The Realms | Recover stale steps, busy games, exhausted budgets and changed schemas without double spending. |
| 4 · Shared play | Exultimate task permissions and common question UI | Human interrupts an agent walk. An old answer or move cannot affect a new invitation. |
| 5 · Operations | Read-only digest, recurring jobs, multiple model profiles and live dashboard | Rebuild a partial board day, preserve IDs and keep one profile's strategy out of every other profile. |

**First decision to make after the sketch.** Implement pairing and delivery receipts in Afterbaud and the shared door library, then prove the same interaction in Exultimate and a conventional ANSI door. That establishes the platform boundary before writing eight separate integrations.
