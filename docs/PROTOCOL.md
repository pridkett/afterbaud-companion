# Companion presence and private questions

The `run` service uses version 1 of the four MCP companion tools below.
The separate foreground `listen` command still uses Exultimate tools.
The game bridge and rollout scenarios describe the board and game side.

## Three different signals

| Signal | What it proves | Lifetime |
| --- | --- | --- |
| Recent MCP credential | A client called the board | Configurable, currently five minutes by default |
| Game roster | A terminal, console or recent action participated in one installation | Terminal lifetime or a two-minute idle timer for MCP visits |
| Companion lease | A specific helper is listening and has capacity to answer | Renew every 15 seconds, expire after 45 seconds by default |

Only the last signal should light the game's **Ask companion** indicator. A generic client listing games, a stuck inference job and a dashboard reading statistics must never imply that help is available. A lease alone reveals no game content and consumes no character slot. **Available** means a client can take a question. **Thinking** means it has accepted one. **Away** means its budget, model or connection is unavailable.

## Transport and ownership

Keep the board's stateless Streamable HTTP MCP endpoint. Add a small in-memory registry keyed by authenticated board, account, credential and a server-issued instance ID. Bind each session invitation to the installation, character, terminal generation and selected instance. Keep opaque lease secrets out of logs and user interfaces. Let a player pick between multiple named helpers in their game. Never reveal other accounts' device names.

| Operation | Caller | Result |
| --- | --- | --- |
| `afterbaud_companion_register` | Companion | Negotiates protocol version and capabilities. Returns lease, expiry, event cursor and authorized installation IDs. |
| `afterbaud_companion_sync` | Companion | Renews the lease, acknowledges events, updates availability and fetches only addressed events after a cursor. |
| `afterbaud_companion_reply` | Companion | Accepts one private response for a live invitation and question. Returns the same receipt on exact retry. |
| `afterbaud_companion_leave` | Companion | Releases only this instance and cancels its pending jobs. |
| Local game bridge | Authenticated door worker | Gets a minimal availability snapshot, binds or withdraws a player's invitation, submits questions and receives replies. |

The bridge should use a board-owned local socket or existing protected worker channel with per-launch authentication. Do not put a player's MCP key in a game environment. The bridge derives identity from the trusted terminal launch, links it to the connected character and refuses arbitrary account lookup. Games that cannot run a live bridge can support a private board overlay with no gameplay state. Never inject a chat command into an unknown console prompt.

**Capacity.** Start with short sync calls and an optional bounded wait. One long wait per idle client could exhaust the board's request slots. Put waiting subscribers under a separate bounded quota, or use jittered short polling until that exists. Return server-directed backoff. Multiplex all games for the profile through one cursor. Activity, billing and the player roster must ignore heartbeat traffic.

## Service behavior

The service registers the selected installation IDs with version 1 and a
display name. It keeps the returned instance ID, lease and cursor in memory.
A single sync handles every game, acknowledging only through the selected question.
Other invitations stay on the board so withdrawal or expiry during a
slow request prevents a later model call. It polls every 1.5–2 seconds or sooner for a shorter
renewal interval, new events, status changes or completed inference.
While out of budget it renews as away at the board's heartbeat interval.

Alongside renewal, the helper checks for pending Kitty Planets questions
on compatible installations with Player read and write access. It checks
one worker every two seconds while idle, rotating between installations.
Before answering, it rechecks the grant, question and revision. An
unconfirmed reply is never retried for the same revision. Locally submitted
dashboard questions share the helper connection and budget without
posting questions or answers to the board.

Only submitted questions for authorized, selected games can invoke
the hints model. One inference runs at a time. A newer question on the same
invitation displaces an older one. The helper discards a rejected answer
and keeps polling for replacements. If a model fails, the helper sends
a fixed suggestion to ask again later. A lost board connection cancels
inference and drops the queue and lease. Each reconnect rechecks identity
and grants, then starts a new registration with no invitations.

## A round trip

1. The game offers an invite after the board confirms availability. The player selects a helper and grants tips. The game shows the active mode and a disconnect key.
2. The game submits a private question only when the player presses Send. Include a small, player-visible projection if authorized. Keep drafts, other chat, hidden game state, IDs used internally by the game and screen images out.
3. The helper acknowledges the event and sets its status to thinking. The game remains playable. A model failure becomes a visible retry option. Do not ask the player to retype a question that is already pending.
4. The board checks the lease, account, current grants, invitation generation, question ID, deadline and response size at delivery. The game verifies the same live character and displays the answer only to its owner. Reject stale replies. Queue at most one unanswered question per invite initially. A newer question supersedes the older one.
5. On human takeover, cancel uncommitted jobs and reject their old revisions. On disconnect, credential downgrade, expiry, realm transition or restart, drop the invitation and private contents. Reconnect can advertise availability again. Only an explicit invitation can restore control.

Example event, with fictitious opaque references

```json
{
  "cursor": "c082",
  "kind": "question",
  "game": "exultimate",
  "invite": "i7",
  "generation": 3,
  "question_id": "q14",
  "mode": "tips",
  "text": "How do I take this key?",
  "context": {"panel":"world","objects":[{"name":"key","east":2,"south":0}]},
  "ttl_seconds": 45
}
```

A reply contains the invitation, generation, question ID, unique reply ID and one printable line. Reject slash commands, terminal control sequences and conflicting duplicate IDs. Store only a receipt hash for short-lived deduplication. Never treat a question, quoted name or model response as a grant. A game move still goes through that game's normal authenticated action tool.

## Acceptance tests

- Two profiles on one machine, same game and different board IDs. No cross-delivery or shared notes.
- Two keys on one account. Only the selected helper sees the event. Revoke it mid-answer and confirm delivery fails.
- Player asks the same question twice. A late reply to the first cannot satisfy the second.
- A terminal resumes after a network drop. A stale move and stale reply both fail.
- A helper with no model budget appears unavailable. Idle listeners generate zero model requests.
- Saturate subscriber capacity. Normal game requests still succeed. Honor board, user and key limits.
- A legacy exclusive console stays live while its player asks for advice. No second console opens and no turns are spent.
- Repeat a checkout after a simulated lost receipt. Reconcile against the authoritative activity log before considering another write.

## Implementation references

The existing separation is visible in Afterbaud's [credential tracking](https://github.com/pridkett/afterbaud/blob/460f9e3/internal/bbs/mcp_presence.go), [game roster](https://github.com/pridkett/afterbaud/blob/460f9e3/internal/bbs/game_presence.go), [tool discovery](https://github.com/pridkett/afterbaud/blob/460f9e3/internal/transport/mcp_agent.go) and [checkout validation](https://github.com/pridkett/afterbaud/blob/460f9e3/internal/store/agent_activity.go). The first game path is [Exultimate assistance](https://github.com/pridkett/exultimate/pull/404).
