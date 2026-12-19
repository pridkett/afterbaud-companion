#!/bin/sh
# Local checks against real sibling checkouts. Test-only transport files
# enter the board via Go's read-only overlay. They are never installed.
set -eu
umask 077
here=$(CDPATH='' cd -- "$(dirname "$0")/.." && pwd)
board=${AFTERBAUD_DIR:?Set AFTERBAUD_DIR to your Afterbaud checkout}
doors=${DOORGAMES_DIR:-$(dirname "$here")}
board=$(CDPATH='' cd -- "$board" && pwd)
export GOWORK=off CGO_ENABLED=0
case "${1:-}" in
    feedback) tests='^TestCompanionFeedback$' ;;
    bre) tests='^TestBREYear' ;;
    shift) tests='^TestAutonomousShift' ;;
    outbox) tests='^TestOutbox' ;;
    usurper)
        tests='^TestUsurper'
        command -v agentterm >/dev/null || { echo 'Install AgentTerm on PATH.' >&2; exit 1; }
        ;;
    ''|measure)
        tests='^Test(PrivatePairing|Outbox)'
        command -v agentterm >/dev/null || { echo 'Install AgentTerm on PATH.' >&2; exit 1; }
        data=${EXULTIMATE_DATA:?Set EXULTIMATE_DATA to your Black Gate STATIC directory}
        EXULTIMATE_DATA=$(CDPATH='' cd -- "$data" && pwd)
        export EXULTIMATE_DATA
        if [ "${1:-}" = measure ]; then
            tests='^TestSharedPlay$'
            isle=${EXULTIMATE_TEST_SI:?Set EXULTIMATE_TEST_SI to your Serpent Isle STATIC directory}
            EXULTIMATE_TEST_SI=$(CDPATH='' cd -- "$isle" && pwd)
            export EXULTIMATE_TEST_SI
        fi
        ;;
    *) echo 'usage: ./scripts/pairing.sh [outbox|shift|bre|usurper|measure|feedback]' >&2; exit 1 ;;
esac
unset COMPANION_CONFIG AFTERBAUD_MCP_TOKEN AFTERBAUD_MCP_URL COMPANION_MODEL COMPANION_MODEL_KEY COMPANION_MODEL_URL COMPANION_MODELS
# Keep Unix worker socket paths short, including on macOS.
root=$(mktemp -d /tmp/ab-test.XXXXXXXX)
trap 'rm -rf "$root"' EXIT
export FIXTURE_BIN="$root" TMPDIR="$root"
(cd "$here" && go build -o "$root/companion" ./cmd/companion)
if [ "${1:-}" = bre ]; then
    bre=${BRE_SOURCE_DIR:-$doors/bre}
    bre=$(CDPATH='' cd -- "$bre" && pwd)
    python3 - "$here" "$bre" "$root" <<'PYTHON'
import json, pathlib, sys
repo, bre, root = map(pathlib.Path, sys.argv[1:])
files = {str(bre/"cmd/bre/seed_test.go"): str(repo/"testdata/bre/seed_test.go")}
(root/"seed.json").write_text(json.dumps({"Replace": files}))
PYTHON
    (cd "$bre" && go build -o "$root/bre-native" ./cmd/bre &&
        go test -overlay="$root/seed.json" -c -o "$root/seed" ./cmd/bre)
    ln -s bre-native "$root/second-realm"
    export BRE_FIXTURE_DATA="$bre/internal/data/testdata/played/GAME.DAT"
elif [ "${1:-}" = usurper ]; then
    usurper=${USURPER_DIR:-$doors/usurper}
    (cd "$usurper" && go build -o "$root/usurper-go" ./cmd/usurper)
elif [ "${1:-}" != measure ] && [ "${1:-}" != feedback ]; then
    pit=${THEPIT_DIR:-$doors/thepit}
    (cd "$pit" && go build -o "$root/thepit" ./cmd/thepit)
    if [ "${1:-}" = shift ]; then ln -s thepit "$root/summit"; fi
fi
if [ -z "${1:-}" ] || [ "${1:-}" = measure ]; then
    exultimate=${EXULTIMATE_DIR:-$doors/exultimate}
    (cd "$exultimate" && go build -o "$root/exultimate" ./cmd/exultimate)
fi
python3 - "$here" "$board" "$root" <<'PY'
import json, pathlib, sys
repo, board, root = map(pathlib.Path, sys.argv[1:])
files = {str(board / "internal/transport" / ("ab_" + f.name)): str(f)
         for f in (repo / "testdata/board").glob("*_test.go")}
files[str(board / "internal/bbs/ab_expiry_test.go")] = str(repo / "testdata/bbs/expiry_test.go")
files[str(board / "internal/bbs/ab_fixture_seat.go")] = str(repo / "testdata/bbs/seat.go")
(root / "overlay.json").write_text(json.dumps({"Replace": files}))
PY
timeout=120s
if [ "${1:-}" = measure ]; then
    timeout=4m
    (cd "$board" && go test -count=1 -v -overlay="$root/overlay.json" ./internal/bbs -run '^TestSharedGrantExpiry$')
    for data in "$EXULTIMATE_DATA" "$EXULTIMATE_TEST_SI"; do
        (cd "$exultimate" && EXULTIMATE_DATA="$data" go test -count=1 -v ./internal/worldsrc ./cmd/exultimate \
            -run '^Test(HiddenWorldEquality|CoveredAndDarkPixels|CameraPageBudget|CompanionTask|HeadlessBroker)$') >"$root/privacy.log" || {
                echo "Engine checks failed. Run the tests locally for details." >&2
                exit 1
            }
        for name in HiddenWorldEquality CoveredAndDarkPixels CameraPageBudget CompanionTask HeadlessBroker; do
            grep "^--- PASS: Test$name " "$root/privacy.log" || { echo "Missing or skipped Test$name" >&2; exit 1; }
        done
        grep 'camera deltas' "$root/privacy.log"
    done
    (cd "$here" && go test -count=1 ./internal/shift -run '^TestExultimate')
fi
cd "$board"
go test -timeout "$timeout" -count=1 -v -overlay="$root/overlay.json" ./internal/transport -run "$tests"
