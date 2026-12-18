# Shared play measurements

Run from the companion checkout with Go 1.26.5 or newer, Python 3,
AgentTerm on PATH and the current Afterbaud and Exultimate checkouts.
Point both data variables at your own local game installations.

```sh
export AFTERBAUD_DIR=/path/to/afterbaud
export EXULTIMATE_DIR=/path/to/exultimate
export EXULTIMATE_DATA=/path/to/ULTIMA7/STATIC
export EXULTIMATE_TEST_SI=/path/to/SERPENT/STATIC
./scripts/pairing.sh measure
```

This builds local binaries, overlays tests into the board checkout and
starts a loopback broker, real game workers and a local HTTP model
fixture. Each profile gets a separate account, key, save and home in a
private temporary directory. The script removes them on exit. Keep
game data outside the repositories. No screenshots or remote inference
service are needed. Allow about two minutes with warm Go caches.

## What the checks cover

* Both AgentTerm profiles start each campaign at 100 × 30. ANSI verifies
  that the game explains the graphics requirement on F2, stays playable
  and shares nothing. Kitty exercises pairing. It cancels an unsent
  draft, asks five questions and approves four individual F3 tasks.
  The fixture checks the draft marker at the game socket and allows only
  text and the expected visible fields at the model. Each tip incurs a
  100 ms model delay. Task replies take three seconds unless cancelled.
  Once the model starts, AgentTerm interrupts three tasks with F3 and
  one with manual movement. No task reply may be delivered.
* A board test expires a play credential between two polls and requires
  rejection of both the next poll and a new proposal. The engine tests
  also interrupt a walk after one step, deny stale approvals and check
  grant loss. The companion shift tests cover takeover and lease expiry.
* The two headless visits use the real deterministic CLI, a reserved
  account and a 32-turn budget. Each must file one checkout and avoid
  model calls and image requests. The test checks the game responses
  for PNG data. Kitty graphics sent to the human terminal are expected.
* Exultimate compares the helper scene and structured observations,
  including deterministic handles, revisions and unchanged waits, across
  matching worlds with closed containers, an upstairs item, offscreen
  objects and hidden movement. A separate test checks covered and dark
  pixels. Eighty camera moves must reconstruct the full visible page
  without a PNG. Missing or skipped engine checks fail the run.

## Local baseline

Measured on macOS arm64 with Go 1.27.4, companion `7778878` plus this
suite, Afterbaud `760f64e` and Exultimate `c46ecab`. Each cell gives
**median / p95 / maximum**. With fewer than 20 samples the nearest-rank
p95 equals the maximum. These short runs detect gross changes and
privacy violations. For capacity planning, collect longer runs.

| Measure | Black Gate | Serpent Isle |
| --- | ---: | ---: |
| Question to answered poll, ms | 2002 / 2005 / 2005 | 1503 / 2004 / 2004 |
| Model service, ms | 101 / 101 / 101 | 101 / 101 / 101 |
| Question minus model, ms | 1901 / 1904 / 1904 | 1402 / 1903 / 1903 |
| Board socket round trips per question, µs | 798 / 916 / 916 | 592 / 770 / 770 |
| Question scene, bytes | 894 / 900 / 900 | 873 / 883 / 883 |
| Task consent to interruption, ms | 580 / 814 / 814 | 682 / 971 / 971 |
| Interrupt key to cancellation, µs | 202 / 262 / 262 | 289 / 968 / 968 |
| Headless look, bytes | 304 / 607 / 607 | 247 / 626 / 626 |
| Headless look, µs | 3158 / 5464 / 5464 | 3126 / 5259 / 5259 |
| Camera update, bytes | 446 / 520 / 520 | 445 / 446 / 446 |

| Activity | Black Gate | Serpent Isle |
| --- | ---: | ---: |
| Tip calls per minute | 33.7 | 35.7 |
| Task calls per minute | 35.7 | 32.3 |
| Idle MCP requests over 3.5 s | 2 | 2 |
| Idle MCP bytes up / down | 932 / 1284 | 932 / 1284 |
| Headless visit, ms | 7360 | 6169 |
| Headless look count | 11 | 9 |

Idle and headless inference were both zero. Calls per minute extrapolate
from the elapsed time for each active phase, including scripted input.
Idle load counts MCP HTTP bodies, excluding headers. Scene and look
sizes count the JSON context and structured content respectively,
excluding envelopes. Both camera runs used 80 deltas, compared with
median full pages of 641 and 636 bytes.

The question clock starts at the game's private socket and stops when
the proxy returns the answered poll. Model service covers the local
handler through its simulated delay. The per-sample remainder includes
helper synchronization, transport, broker work and the game's 500 ms
poll interval. The socket row is the sum of the ask and poll exchanges
within that time. Task consent starts at the game's approved proposal.
The key clock starts when the test sends the AgentTerm command. Both
stop at the game's cancel request, before the next frame. Headless
look timing spans the board HTTP handler including the worker.

Compare like campaigns and profiles. The test fails on p95 above 3.5 s
for questions or approved tasks, 500 ms for interrupt keys or fixture
model service, 3.3 s for non-model time, 100 ms for socket exchanges
per question or headless look, or 1,500 bytes per scene or look.
Idle traffic must stay within three requests and 4 KiB downstream.
The camera test requires a median under 500 bytes and at least 41
camera deltas. The timing margins allow for local scheduling jitter.
