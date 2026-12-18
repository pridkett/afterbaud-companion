#!/bin/sh
# Exercise the module in isolation. No board or inference service is required.
set -eu
cd "$(dirname "$0")/.."
export GOWORK=off CGO_ENABLED=0
unset AFTERBAUD_SYSOP_URL AFTERBAUD_SYSOP_TOKEN COMPANION_CONFIG AFTERBAUD_MCP_TOKEN AFTERBAUD_MCP_URL COMPANION_MODEL COMPANION_MODEL_KEY COMPANION_MODEL_URL COMPANION_MODEL_API COMPANION_MODELS
command -v agentterm >/dev/null || { echo "Install AgentTerm and add agentterm to PATH." >&2; exit 1; }
unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
    printf 'Run gofmt on the following files\n%s\n' "$unformatted" >&2
    exit 1
fi
go test -count=1 ./...
go vet ./...
tmp=$(mktemp -d "${TMPDIR:-/tmp}/companion-check.XXXXXXXX")
trap 'rm -rf "$tmp"' EXIT
# Supply an unpacked release to exercise the exact executable being shipped.
case $# in
    0) go build -trimpath -ldflags="-s -w" -o "$tmp/companion" . ;;
    1) cp "$1" "$tmp/companion" ;;
    *) echo "Usage: $0 [absolute-path-to-companion]" >&2; exit 1 ;;
esac
"$tmp/companion" version
for profile in ansi kitty; do
    echo "AgentTerm smoke test ($profile)"
    set -- demo
    if [ "$profile" = kitty ]; then
        set -- demo -kitty
        echo 'wait-images 1' > "$tmp/test.txt"
    else
        echo 'wait A F T E R B A U D' > "$tmp/test.txt"
    fi
    cat >> "$tmp/test.txt" <<'SCRIPT'
wait Tips only
expect OFFLINE DEMO
keys space
wait Shared play
keys space
wait Player has priority
keys 2
wait PLAY QUEUE
keys 3
wait SAMPLE DIGEST
keys x
wait Disconnected
keys q
wait-exit
SCRIPT
    agentterm run --cols 80 --rows 24 --cell 10x20 --profile "$profile" \
        --dir "$tmp" --out "$tmp" --script "$tmp/test.txt" -- "$tmp/companion" "$@"
done

COMPANION_DASHBOARD_TEST_BIN="$tmp/companion" go test -count=1 -v ./testdata/dashboard
COMPANION_DASHBOARD_TEST_BIN="$tmp/companion" go test -count=1 -v -run '^TestHomeTerminal$' ./internal/cli
