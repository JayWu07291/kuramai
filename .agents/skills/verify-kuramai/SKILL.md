---
name: verify-kuramai
description: Drive and verify the real Kuramai personal bookkeeping app (compiled kuramai CLI binary and headless MyGo app/ios screen renderer) in an isolated disposable data directory, capture reproducible proof artifacts, and clean up scratch state. Use whenever verifying CLI subcommands, cliproto JSON responses, SQLite ledger mutations, seed/import/export workflows, R2 snapshot sync, or app/ios UI views and transitions.
---

# Verify Kuramai

Kuramai has two user-facing surfaces:

1. **Primary verifiable surface — `kuramai` CLI (`./cmd/kuramai`)**: a Go binary targeting Windows PCs (DPAPI credential storage) and testable locally on Linux/WSL or Windows using isolated `LOCALAPPDATA` directories, deterministic seed data (`./cmd/seed`), and optional local fake R2 HTTP storage.
2. **Secondary surface — iPhone app (`./app/ios`, MyGo)**: runs natively on iPhone via SideStore (`Kuramai` / `Kuramai 測試`). On Linux/Windows development machines, its views, layout, and transitions are rendered headlessly through `KURAMAI_SCREENS=<dir> go test ./app/ios -run TestScreenCheck` and driven via `ui.NewTester`.

Read [`features/README.md`](./features/README.md) before driving a feature. It is the maintained verification map for user-facing journeys.

## Launch

Every run uses a fresh scratch directory (`/tmp/kuramai-verify-<run-id>`) and a separate proof directory (`/tmp/kuramai-verify-evidence-<run-id>`). Two runs can execute side by side without sharing files or ports because `cmd/kuramai` honors `LOCALAPPDATA` on both Linux and Windows (`$LOCALAPPDATA/kuramai/test.db`) and the local R2 server binds to `127.0.0.1:0`.

### Empty ledger (for import, init, or clean-state verification)

```bash
.agents/skills/verify-kuramai/scripts/verify-kuramai.sh launch --run-id "<run-id>"
```

### Seeded ledger (14 months of deterministic bookkeeping data)

```bash
.agents/skills/verify-kuramai/scripts/verify-kuramai.sh launch --run-id "<run-id>" --seed --today 2026-11-12
```

### Ready signal

`launch` prints `READY` followed by `RUN_DIR=...`, `EVIDENCE_DIR=...`, `KURAMAI_BIN=...`, `KURAMAI_DATA_DIR=...`, `EXPECTED_VERSION=verify-<short-sha>`, and `BUILD_MODE=...`. When `--seed` is set, `cmd/seed --env local` runs to completion before `READY` is printed, so `$KURAMAI_DATA_DIR/test.db` is migrated, seeded, and closed before any drive begins.

### Optional local R2 endpoint (for sync, pair, snapshots, and key rotation)

```bash
.agents/skills/verify-kuramai/scripts/verify-kuramai.sh r2-start --run-dir "/tmp/kuramai-verify-<run-id>"
```

`r2-start` starts an isolated HTTP S3/R2 server on `127.0.0.1:<ephemeral-port>`, writes its PID and URL into `$RUN_DIR/r2.pid` and `$RUN_DIR/r2.url`, checks `GET /_health`, and prints `R2_READY` with `R2_URL`, `R2_BUCKET`, `R2_ACCESS_KEY`, and `R2_PID`.

### Platform stand-in disclosure

- **Windows (`GOOS=windows`)**: `launch` compiles `./cmd/kuramai` directly (`BUILD_MODE=native-dpapi`), using real Windows DPAPI (`sync/creds_windows.go`).
- **Linux/macOS (`GOOS!=windows`)**: `sync/creds_other.go` makes `NewDPAPICredStore` return `errors.ErrUnsupported`, which blocks every `--env` subcommand. Following `cliproto/exec_test.go`, `launch` passes a temporary Go `-overlay` replacing `cmd/kuramai/creds_default.go` with `cliproto/testdata/plain_creds.go` (`BUILD_MODE=overlay-plain-creds`). This overlay is a stand-in for Windows DPAPI; Windows DPAPI itself is not exercised on Linux (compile-checked via `go run ./cmd/check windows` and unit-tested on Windows CI).
- **Local fake R2 (`r2-start`)**: implements SigV4 header presence checks, `ListObjectsV2`, `GET`, `PUT` with `If-None-Match: *` (`412`), and `DELETE` against `$RUN_DIR/r2-objects`. It stands in for Cloudflare R2 without touching production or test buckets.
- **Headless iPhone screens (`screens`)**: runs MyGo's software renderer with `fakePlatform` and in-memory credentials. Physical iPhone Keychain, camera QR scanning, `kuramai-test://new` URL scheme launch, and SideStore signing remain unverified until tested on a real iPhone.

## Doctor

Run this read-only check right after `launch` (and after `r2-start`, or whenever anything looks off):

```bash
.agents/skills/verify-kuramai/scripts/verify-kuramai.sh doctor --run-dir "/tmp/kuramai-verify-<run-id>"
```

`doctor` refuses to pass unless:

1. `LOCALAPPDATA` points strictly inside `$RUN_DIR` (never the user's real `$HOME/.config/kuramai` or `%LOCALAPPDATA%\kuramai`).
2. `EVIDENCE_DIR` is outside `$RUN_DIR` so cleanup cannot delete proof artifacts.
3. `$KURAMAI_BIN version --json` exits `0` with `outcome == "ok"` and `data.version == EXPECTED_VERSION` (proving the binary matches this checkout).
4. `$KURAMAI_BIN status --env test --json` exits `0` with `outcome == "ok"` and `data.env == "test"`.
5. If `$RUN_DIR/r2.pid` exists, that PID is alive and `GET <R2_URL>/_health` returns `ok`.

## Drive

### Driving the compiled `kuramai` CLI

Always drive through `verify-kuramai.sh drive`. It sets `LOCALAPPDATA` to the run's isolated directory, blocks `--env prod` outright, echoes stdout/stderr verbatim, returns `kuramai`'s exact exit code, and saves a full transcript to `$EVIDENCE_DIR/<label>.txt` (plus `$EVIDENCE_DIR/<label>.json` when stdout is valid JSON).

```bash
.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive \
  --run-dir "/tmp/kuramai-verify-<run-id>" \
  --label "01-status" \
  -- status --env test --json
```

Stable CLI handles:

- **Explicit `--env test`**: mandatory for all ledger/sync commands; `kuramai` never reads `KURAMAI_ENV` or `ENV`.
- **Structured output `--json`**: single JSON envelope (`protocol_version: 1`, `outcome: "ok"|"partial"|"error"`, `data`, `sync`, `error`). Prefer `--json` for assertions; also verify human text mode when checking formatting.
- **Deterministic exit codes**: `0` ok, `1` error, `2` usage, `3` diverged, `4` auth failed, `5` partial (local write succeeded, sync step failed).
- **JSON stdin/file input**: `categories add --input <path|->` (use `--stdin-file <path>` on `drive` when testing `--input -`).
- **Optimistic concurrency**: `--expected-version <N>` on `categories add` rejects stale writes with `VERSION_CONFLICT`.

### Driving headless iPhone screens (`app/ios`)

Render PNG stills and 5-frame motion strips into `$EVIDENCE_DIR/screens/`:

```bash
.agents/skills/verify-kuramai/scripts/verify-kuramai.sh screens \
  --run-dir "/tmp/kuramai-verify-<run-id>" \
  --pattern "home-ledger"
```

Omit `--pattern` to render every still and motion strip defined in `app/ios/screens_test.go`. Inspect the generated PNGs visually against `DESIGN.md`.

## Evidence

Proof artifacts are stored in `$EVIDENCE_DIR` (default `/tmp/kuramai-verify-evidence-<run-id>`), outside `$RUN_DIR` so cleanup never deletes them:

- CLI transcripts: `$EVIDENCE_DIR/<label>.txt` (timestamp, exact command, exit code, stdout, stderr) and `$EVIDENCE_DIR/<label>.json` (when `--json` is used).
- Exported/backed-up artifacts copied for inspection: `$EVIDENCE_DIR/artifacts/` (e.g., exported CSV, inspected `.db` header/metadata).
- iPhone screen PNGs and test logs: `$EVIDENCE_DIR/screens/*.png` and `$EVIDENCE_DIR/screens-test.log`.

Proof standards:

1. **Drive the real user path**: invoke the compiled `kuramai` binary (never call internal `ledger` setters directly to fake a CLI proof).
2. **Capture action and resulting state**: record both the mutating command and a subsequent read-only view (`list`, `categories list`, `status`, `snapshots list`) proving persistence.
3. **Verify side effects**: check files written on disk (`test.db`, `.bak` pre-import backup, exported CSV without UTF-8 BOM, encrypted snapshot object under `$RUN_DIR/r2-objects/snapshots/`).
4. **Verify dry-runs actually skip writes**: after `--preview` on `import simple-accounting` or `import prepared`, verify `status --env test --json` still reports the prior `ledger_version` and no `.bak` file was created.
5. **Never weaken a mapped journey**: if a precondition is missing, report the failure and document it in that feature's `Gotchas`.

## Cleanup

Always run cleanup after every verification run — including failed iterations — so scratch binaries, disposable SQLite ledgers, and fake R2 processes are never stranded:

```bash
.agents/skills/verify-kuramai/scripts/verify-kuramai.sh cleanup --run-dir "/tmp/kuramai-verify-<run-id>"
```

What `cleanup` does:

1. Validates `--run-dir` matches `/tmp/kuramai-verify-*`.
2. If `$RUN_DIR/r2.pid` exists, verifies that PID's command line contains `$RUN_DIR` and terminates only that process (never kills by process name).
3. Deletes `$RUN_DIR` completely (binary, `-overlay` JSON, disposable SQLite DB, plain credstore files, fake R2 object store).
4. Never deletes `$EVIDENCE_DIR` and prints `EVIDENCE_PRESERVED=<path>` after confirming the directory still exists.

After cleanup, verify the proof directory still exists and contains the expected artifacts (`ls -la "$EVIDENCE_DIR"`).

## Helpers

Both helpers are executable scripts shipped with this skill:

- [`.agents/skills/verify-kuramai/scripts/verify-kuramai.sh`](./scripts/verify-kuramai.sh) — lifecycle and harness driver:
  - `launch [--run-id <id>] [--seed] [--today YYYY-MM-DD] [--evidence-dir <dir>]`
  - `doctor --run-dir <dir>`
  - `drive --run-dir <dir> --label <name> [--stdin-file <path>] -- <kuramai args...>`
  - `r2-start --run-dir <dir> [--bucket <name>] [--access-key <id>]`
  - `r2-stop --run-dir <dir>`
  - `screens --run-dir <dir> [--pattern <subtest>]`
  - `cleanup --run-dir <dir>`
- [`.agents/skills/verify-kuramai/scripts/r2fake_server.py`](./scripts/r2fake_server.py) — Python 3 stdlib local S3/R2 server invoked automatically by `verify-kuramai.sh r2-start` (ephemeral loopback port, SigV4 auth header check, `ListObjectsV2`, `If-None-Match: *` -> `412`).
