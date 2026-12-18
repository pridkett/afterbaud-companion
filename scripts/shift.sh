#!/bin/sh
# Reuse the disposable board and worker setup. No graphics assets needed.
set -eu
exec "$(dirname "$0")/pairing.sh" shift
