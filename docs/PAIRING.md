# Local pairing release check

Use Go 1.26.5 or later, Python 3, AgentTerm on PATH, Afterbaud and the
Companion-enabled checkouts of The PIT! and Exultimate. Set
`EXULTIMATE_DATA` to your own Black Gate STATIC directory. Keep the data
outside the repositories. The script expects the two games beside this
repository by default. To specify each checkout explicitly, run

```sh
export AFTERBAUD_DIR=/path/to/afterbaud
export THEPIT_DIR=/path/to/thepit
export EXULTIMATE_DIR=/path/to/exultimate
export EXULTIMATE_DATA=/path/to/ULTIMA7/STATIC
./scripts/pairing.sh && ./scripts/pairing.sh
```

Each run builds local binaries and overlays Go tests into Afterbaud's
transport package without editing that checkout. It uses a loopback board,
a fresh account and player key, real workers, and a deterministic local
chat endpoint. No external provider or running board is needed.

The socket test exercises competing helpers, consent, idle inference,
replacement during inference, a provider HTTP 503 and withdrawal. AgentTerm
cancels a private draft and asks a question in The PIT! using ANSI, then
invites a helper with F2 and asks in Exultimate using Kitty graphics.
Both sessions require one model request, one board acceptance and one
answer delivered to the game. The fixture checks the model input against
the allowed text fields.

The terminal timings run from the game's ask to its first answered poll.
Counts and byte totals include MCP HTTP bodies during that interval,
including background syncs. They exclude headers, terminal graphics and
model traffic. The script keeps sockets, settings and saves in a private
temporary directory and removes it on exit. It takes no screenshots.
