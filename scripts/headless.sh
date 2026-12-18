#!/bin/sh
# Run a disposable Black Gate worker and a separate client test process.
set -eu
umask 077
here=$(CDPATH='' cd -- "$(dirname "$0")/.." && pwd)
ex=${EXULTIMATE_DIR:?Set EXULTIMATE_DIR to your Exultimate checkout}
ex=$(CDPATH='' cd -- "$ex" && pwd)
data=${EXULTIMATE_DATA:?Set EXULTIMATE_DATA to the Black Gate STATIC directory}
EXULTIMATE_DATA=$(CDPATH='' cd -- "$data" && pwd)
export EXULTIMATE_DATA GOWORK=off CGO_ENABLED=0
unset AFTERBAUD_MCP_TOKEN AFTERBAUD_MCP_URL COMPANION_CONFIG COMPANION_MODEL COMPANION_MODEL_KEY COMPANION_MODEL_URL COMPANION_MODELS
tmp=$(mktemp -d /tmp/ab-headless.XXXXXXXX)
trap 'rm -rf "$tmp"' EXIT
export TMPDIR="$tmp" HEADLESS_TEST_CLIENT="$tmp/client"
python3 - "$here" "$ex" "$tmp" <<'PY'
import json, pathlib, sys
repo, game, tmp = map(pathlib.Path, sys.argv[1:])
for name, package in [("client", repo/"internal/shift"), ("world", game/"cmd/exultimate")]:
    files = {str(package/"ab_headless_test.go"):str(repo/"testdata/headless"/(name+"_test.go"))}
    (tmp/(name+".json")).write_text(json.dumps({"Replace":files}))
PY
cd "$here"
go test -overlay="$tmp/client.json" -c -o "$HEADLESS_TEST_CLIENT" ./internal/shift
cd "$ex"
go test -overlay="$tmp/world.json" -count=1 -timeout 180s -v -run '^TestCompanionWorker$' ./cmd/exultimate >"$tmp/log" 2>&1 || { tail -40 "$tmp/log"; exit 1; }
cat "$tmp/log"
grep -q '^--- PASS: TestCompanionWorker ' "$tmp/log" || { echo 'Headless run skipped. Check the game data.' >&2; exit 1; }
