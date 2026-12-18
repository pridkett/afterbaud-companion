#!/bin/sh
# Optional operator check. Workers use temporary worlds, never a live board.
set -eu
umask 077
here=$(CDPATH='' cd -- "$(dirname "$0")/.." && pwd)
export GOWORK=off CGO_ENABLED=0
: "${AFTERBAUD_DIR:?Set AFTERBAUD_DIR to the Afterbaud checkout}"
: "${EXULTIMATE_DATA:?Set EXULTIMATE_DATA to the Black Gate STATIC directory}"
: "${EXULTIMATE_TEST_SI:?Set EXULTIMATE_TEST_SI to the Serpent Isle STATIC directory}"
AFTERBAUD_DIR=$(CDPATH='' cd -- "$AFTERBAUD_DIR" && pwd)
DOORGAMES_DIR=$(CDPATH='' cd -- "${DOORGAMES_DIR:-$(dirname "$here")}" && pwd)
EXULTIMATE_DATA=$(CDPATH='' cd -- "$EXULTIMATE_DATA" && pwd)
EXULTIMATE_TEST_SI=$(CDPATH='' cd -- "$EXULTIMATE_TEST_SI" && pwd)
export AFTERBAUD_DIR DOORGAMES_DIR EXULTIMATE_DATA EXULTIMATE_TEST_SI
export EXULTIMATE_DIR="$DOORGAMES_DIR/exultimate"
export USURPER_DIR="$DOORGAMES_DIR/usurper"
export BRE_SOURCE_DIR="$DOORGAMES_DIR/bre"
export THEPIT_DIR="$DOORGAMES_DIR/thepit"
unset AFTERBAUD_MCP_TOKEN AFTERBAUD_MCP_URL AFTERBAUD_SYSOP_TOKEN AFTERBAUD_SYSOP_URL
unset COMPANION_CONFIG COMPANION_MODEL COMPANION_MODEL_URL COMPANION_MODEL_KEY COMPANION_MODELS
command -v agentterm >/dev/null
command -v python3 >/dev/null
cd "$here"
tmp=$(mktemp -d /tmp/ab-doors.XXXXXXXX)
trap 'rm -rf "$tmp"' EXIT
for worker in tradewars therealms kitty-planets; do
    (cd "$DOORGAMES_DIR/$worker" && go build -o "$tmp/$worker" "./cmd/$worker")
done
export TRADEWARS_BIN="$tmp/tradewars" REALMS_TEST_BINARY="$tmp/therealms" KITTY_PLANETS_BIN="$tmp/kitty-planets"
# Check actual PASS lines so a missing test or skipped worker fails the run.
go test -count=1 -v ./internal/shift >"$tmp/jobs.log" 2>&1 || { tail -50 "$tmp/jobs.log"; exit 1; }
for name in TradeWarsWorker RealmsWorker PlanetsWorker; do
    grep "^--- PASS: Test$name " "$tmp/jobs.log" || { echo "Missing or skipped Test$name" >&2; exit 1; }
done
for test in pairing pairing shift feedback usurper bre measure; do
    echo "Verifying $test"
    if [ "$test" = pairing ]; then
        ./scripts/pairing.sh
    else
        ./scripts/pairing.sh "$test"
    fi
done
./scripts/headless.sh
