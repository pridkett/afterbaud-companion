# Local release checklist

## First launch from an archive

Choose the archive for your OS and CPU. On macOS, use `darwin-arm64` for
Apple silicon and `darwin-amd64` for Intel. On Linux, use `linux-arm64`
for aarch64 or `linux-amd64` for x86_64. In a fresh directory with the
archives and a trusted SHA256SUMS, verify before extracting. Substitute
your filename below. With only one archive, select its exact checksum line.

```sh
archive=companion-v0.1.0-rc1-darwin-arm64.tar.gz
awk -v name="$archive" '$2 == name' SHA256SUMS | shasum -a 256 -c - || exit 1
tar -xzf "$archive" || exit 1
./companion version
./companion help start
./companion demo
```

On Linux replace `shasum -a 256 -c -` with `sha256sum -c -`. Check that
the reported label, full commit and target match your build. Checksums
detect corruption. Authenticate the source separately. These local builds
have no Developer ID signature or notarization.

Use an 80 × 24 UTF-8 terminal. Try **Space**, **2**, **3** and **Q**.
The demo needs no credentials or network. For the pixel banner run
`./companion demo -kitty` in a Kitty graphics terminal. Install the
executable in a private directory on PATH to use the commands below.

### Connect when ready

1. Run `companion config init`. Edit the file printed by
   `companion config path` using the [TOML example](../README.md#save-your-settings).
   Use a dedicated Player key for your selected games. For hints, supply
   a chat completions URL, installed model ID and optional separate key.
   Use HTTPS outside loopback. Use named model profiles for Anthropic
   Messages or OpenAI Responses. Review [provider data and limits](MODELS.md)
   with `companion model show`. The optional `model check` sends a fictional
   request that may incur charges.
2. Run `companion scan`, then `companion init -profile home`. Select games
   by installation ID. Check `companion scan -profile home` against the
   [game matrix](GAMES.md). Confirm current grants before playing.
3. Run `companion run -profile home -name Guide`. Invite Guide from a
   supported game. Use a second terminal for `companion status -profile home`
   or `companion dashboard -profile home`. **Q** detaches the dashboard.
   Use `companion stop -profile home` to end the helper. Run it again
   and re-invite after a disconnect. [Night Shift](NIGHT.md) runs separately.

### Recover, upgrade or uninstall

After an interrupted game, stop automatic launches. Review
`companion night status -profile home`, the [journal](JOURNAL.md) and
the [outbox](REPORT.md) with the original visit ID. Check board activity
before resuming. Keep pending records intact to avoid duplicate actions.

Before upgrading, pause Night Shift, wait for seat release, end watchers
and listeners and stop each helper. Back up the following privately.

- Locate TOML with `companion config path`. Keep external token files,
  model settings, plans, exports and any separate SysOp feedback root.
- Profiles, journals, notebooks and receipts live in `afterbaud-companion`
  under `~/Library/Application Support` on macOS or
  `$XDG_CONFIG_HOME` (default `~/.config`) on Linux. On macOS, TOML
  defaults to `~/.config/afterbaud-companion/config.toml` separately.

Verify and try the new binary in a fresh directory. Keep the previous
executable, replace the installed copy and run `scan -profile home`
before restarting services. If a check fails, stop and investigate.
Avoid restoring stale receipts or running two versions against one profile.

To uninstall, stop all processes and disable any supervisor jobs you
added. Remove the executable. Revoke dedicated keys at their issuers,
clear their secret store entries and unset environment overrides.
After resolving pending work, remove only the private files you no longer
need. Removing local files leaves game saves and submitted reports on
the board.

## Build and verify locally

Use Git, tar, Python 3.9+, Go 1.26.5+ and [AgentTerm](https://github.com/pridkett/agentterm)
on PATH. Race tests need a native C compiler. The shipped executable
needs no Go installation. Linux builds use `CGO_ENABLED=0` for static
linkage. macOS binaries still use system libraries. For remote HTTPS,
named time zones and optional keychain references, provide OS trust roots,
zone data and the system credential tool (`security` or `secret-tool`).

1. Check out the intended commit and review its source and dependencies.
   In a clean environment without player or provider credentials, populate
   the Go module cache once with `GOWORK=off go mod download` if needed.
   An offline machine can reuse a populated cache. No hosted runner,
   game assets, live accounts or model requests are required.
2. Run these commands from the repository root. Use the same Go patch
   version, build environment, Python and zlib for byte comparisons.
   Record tool versions, the Git revision and any skipped checks.

```sh
set -eu
export GOWORK=off GOTOOLCHAIN=local GOPROXY=off
git status --short
git rev-parse HEAD
go version
go mod verify
./scripts/check.sh
CGO_ENABLED=1 go test -race -count=1 ./...
label=v0.1.0-rc1
out=$(mktemp -d)
./scripts/release.py "$label" "$out/first"
./scripts/release.py "$label" "$out/second"
diff -r "$out/first" "$out/second"
(cd "$out/first" && shasum -a 256 -c SHA256SUMS)
for archive in "$out/first"/*.tar.gz; do
    test "$(tar -tzf "$archive")" = companion
    dir="$out/$(basename "$archive" .tar.gz)"
    mkdir "$dir"
    tar -xzf "$archive" -C "$dir"
    file "$dir/companion"
done
host="$out/companion-$label-$(go env GOHOSTOS)-$(go env GOHOSTARCH)/companion"
"$host" version
"$host" model compare
./scripts/check.sh "$host"
```

Use `sha256sum -c SHA256SUMS` on Linux. Run the race command on supported
hosts. The packager requires a new output directory outside the checkout.
Each invocation builds a fresh Git archive of HEAD's module files,
`cmd` and `internal`. Staged and untracked files are excluded. Review
any embedded resources before release. Each output archive should contain
one executable and no settings, credentials, notes, generated state,
captures or original game files. Inspect both Linux outputs for
`statically linked`. On each runnable target, repeat first launch from a
fresh home and record the OS, architecture and any emulation.

3. [Standalone checks](CHECKS.md) cover formatting, vet, deterministic
   board and model fixtures, demo and dashboard in AgentTerm ANSI and
   Kitty. The optional cross-project checks below also need local
   Afterbaud and door checkouts with populated caches. Set DOORGAMES_DIR
   to the parent of thepit, exultimate, usurper, bre, tradewars, therealms
   and kitty-planets. Use your own campaign directories outside the repos.
   Optionally set [PENDING_DAYS](FEEDBACK.md) to the absolute path to the
   SysOp helper script for the feedback compatibility check.

```sh
AFTERBAUD_DIR=../afterbaud DOORGAMES_DIR=.. \
  EXULTIMATE_DATA=/absolute/ULTIMA7/STATIC \
  EXULTIMATE_TEST_SI=/absolute/SERPENT/STATIC ./scripts/verify-doors.sh
```

4. Record the commands, checksums, fixture revisions and actual coverage
   in the release PR. The initial platform checks use Go 1.27.4 on
   macOS 27.2.1 arm64. These checks measure terminal behavior and local fixtures.
   Treat other worker versions, custom installations and hosted provider
   compatibility as experimental. No model quality or live board test
   is implied.

| Target | Local coverage |
| --- | --- |
| darwin-arm64 | Native CLI, offline tests, race, vet and both AgentTerm profiles |
| darwin-amd64 | Cross-compiled only. Intel macOS execution untested |
| linux-arm64 | Cross-built, static ELF inspected, Docker demo with both AgentTerm profiles |
| linux-amd64 | Cross-built, static ELF inspected, emulated Docker demo with both AgentTerm profiles |
