---
name: verify-kuramai
description: Drive and verify the real Kuramai personal bookkeeping app (compiled kuramai CLI binary and headless MyGo app/ios screen renderer) in an isolated disposable data directory, capture reproducible proof artifacts, and clean up scratch state. Use whenever verifying CLI subcommands, cliproto JSON responses, SQLite ledger mutations, composite views, batch writes, seed/import/export/backup workflows, R2 snapshot sync, local statement reconciliation, or app/ios UI views and transitions.
---

# Verify Kuramai

Kuramai has two user-facing surfaces:

1. **Primary verifiable surface — `kuramai` CLI (`./cmd/kuramai`)**: a Go binary targeting Windows PCs (DPAPI credential storage) and testable locally on Linux/WSL or Windows using isolated `LOCALAPPDATA` directories, deterministic seed data (`./cmd/seed`), and optional local fake R2 HTTP storage.
2. **Secondary surface — iPhone app (`./app/ios`, MyGo)**: runs natively on iPhone via SideStore (`Kuramai` / `Kuramai 測試`). On Linux/Windows development machines, its views, layout, and transitions are rendered headlessly through `KURAMAI_SCREENS=<dir> go test ./app/ios -run TestScreenCheck` and driven via `ui.NewTester`.

Read [`features/README.md`](./features/README.md) before driving a feature. It is the maintained verification map for user-facing journeys.

## Launch

Every run uses a fresh scratch directory (`/tmp/kuramai-verify-<run-id>`) and a separate proof directory (`/tmp/kuramai-verify-evidence-<run-id>`). `<run-id>` takes letters, digits, `_`, `.`, and `-`, starts with a letter or a digit, and must not start with `evidence-` or contain `..`. `launch` creates both directories with mode `0700`. It refuses a scratch directory or a default proof directory that already exists, and removes the ones it created when the build or the seed fails. Pass `--evidence-dir <dir>` to choose or reuse a proof directory. It must not be a symbolic link, and its real path must be outside the scratch directory. The launch and the other lifecycle commands need `python3`. Two runs can execute side by side without sharing files or ports because `cmd/kuramai` honors `LOCALAPPDATA` on both Linux and Windows (`$LOCALAPPDATA/kuramai/test.db`) and the local R2 server binds to `127.0.0.1:0`.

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

### Evidence directory

- **Default**: `launch` creates `/tmp/kuramai-verify-evidence-<run-id>` itself and fails when that path already exists. When the launch fails later, it removes this directory again.
- **`--evidence-dir <dir>`**: `launch` creates `<dir>` and its missing parents with mode `0700`, or reuses `<dir>` when it exists. It never removes a custom directory, also not when the launch fails. No component of the path may be a symbolic link, except an entry of `/` itself (macOS ships `/tmp` and `/var` as links).
- Both kinds must be outside `$RUN_DIR`. The check compares real paths and also device and inode numbers, so a different spelling on a case-insensitive filesystem is found too.
- `launch` records the real path as `EVIDENCE_DIR` and the identity `<st_dev>:<st_ino>` as `EVIDENCE_DIR_ID` in `env.sh`. Do not move or recreate the directory during a run: `doctor`, `drive`, and `screens` refuse a replaced one.

Run IDs that start with `evidence-` or `lock-`, or contain `.removing.`, are reserved.

### Optional local R2 endpoint (for `sync`, `pair`, `snapshot`, `rotate-key`, and `reconcile commit --sync`)

```bash
.agents/skills/verify-kuramai/scripts/verify-kuramai.sh r2-start --run-dir "/tmp/kuramai-verify-<run-id>"
```

`r2-start` starts an isolated HTTP S3/R2 server on `127.0.0.1:<ephemeral-port>`, writes its PID and URL into `$RUN_DIR/r2.pid` and `$RUN_DIR/r2.url`, checks `GET /_health`, and prints `R2_READY` with `R2_URL`, `R2_BUCKET`, `R2_ACCESS_KEY`, and `R2_PID`.

### Platform stand-in disclosure

- **Windows (`GOOS=windows`)**: `launch` compiles `./cmd/kuramai` directly (`BUILD_MODE=native-dpapi`), using real Windows DPAPI for R2 credentials (`sync/creds_windows.go`) and for saved statement passwords (`internal/dpapi`).
- **Linux/macOS (`GOOS!=windows`)**: `sync/creds_other.go` makes `NewDPAPICredStore` return `errors.ErrUnsupported`, which blocks every subcommand that opens the ledger or R2, and `internal/dpapi` cannot seal statement passwords. Following `cliproto/exec_test.go`, `launch` passes a temporary Go `-overlay` replacing `cmd/kuramai/creds_default.go` with `cliproto/testdata/plain_creds.go` (`BUILD_MODE=overlay-plain-creds`). This overlay stands in for BOTH DPAPI uses: R2 credential storage (`sync/creds_windows.go`) and local password sealing for `reconcile password` (`internal/dpapi`, through `defaultLocalSealer`). Neither is exercised on Linux (compile-checked via `go run ./cmd/check windows` and unit-tested on Windows CI).
- **Local fake R2 (`r2-start`)**: implements SigV4 header presence checks, `ListObjectsV2`, `GET`, `PUT` with `If-None-Match: *` (`412`), and `DELETE` against `$RUN_DIR/r2-objects`. It stands in for Cloudflare R2 without touching production or test buckets.
- **Headless iPhone screens (`screens`)**: runs MyGo's software renderer with `fakePlatform` and in-memory credentials. Physical iPhone Keychain, camera QR scanning, `kuramai-test://new` URL scheme launch, and SideStore signing remain unverified until tested on a real iPhone.

## Doctor

Run this check right after `launch` (and after `r2-start`, or whenever anything looks off). It never changes ledger data, but it is not strictly read-only: on an empty run directory its `status --env test` is the first command to open the ledger, so it creates `test.db` with the default settings and removes an orphaned sync state file.

```bash
.agents/skills/verify-kuramai/scripts/verify-kuramai.sh doctor --run-dir "/tmp/kuramai-verify-<run-id>"
```

`doctor` refuses to pass unless:

1. `LOCALAPPDATA` points strictly inside `$RUN_DIR` (never the user's real `$HOME/.config/kuramai` or `%LOCALAPPDATA%\kuramai`).
2. `EVIDENCE_DIR` is a directory and not a symbolic link, its identity matches `EVIDENCE_DIR_ID`, and it is outside `$RUN_DIR`, so cleanup cannot delete proof artifacts.
3. `$KURAMAI_BIN version --json` exits `0` with a single JSON object whose `protocol_version` is the integer `2` (`"2"`, `2.0`, and `2e0` fail, and so does a document with `NaN` or `Infinity`), `outcome == "ok"`, and `data.version == EXPECTED_VERSION` (proving the binary matches this checkout).
4. `$KURAMAI_BIN status --env test --json` exits `0` with the same `protocol_version`, `outcome == "ok"`, and `data.env == "test"`.
5. If `$RUN_DIR/r2.pid` exists, that PID is alive and `GET <R2_URL>/_health` returns `ok`.

On success it prints `DOCTOR_OK`, `PROTOCOL_VERSION=2`, and the run's version, ledger, and R2 state.

## Drive

### Driving the compiled `kuramai` CLI

Always drive through `verify-kuramai.sh drive`. It sets `LOCALAPPDATA` to the run's isolated directory, blocks `--env prod` outright, echoes stdout/stderr verbatim, returns `kuramai`'s exact exit code, and saves a full transcript to `$EVIDENCE_DIR/<label>.txt` (plus `$EVIDENCE_DIR/<label>.json` when stdout is valid JSON). Before the CLI runs, `drive` checks that `$EVIDENCE_DIR` is still the directory that `launch` recorded, and the writer checks it again. Each file is replaced atomically, also when it is a symbolic link, and a stale `<label>.json` is removed when stdout is not JSON. `<label>` takes letters, digits, `_`, `.`, and `-`, and starts with a letter, a digit, or `_`.

```bash
.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive \
  --run-dir "/tmp/kuramai-verify-<run-id>" \
  --label "01-status" \
  -- status --env test --json
```

Stable CLI handles:

- **Singular resource commands**: `meta`, `status`, `tx`, `account`, `category`, `subcategory`, `merchant`, `tag`, `budget`, `recurring`, `rate`, `view`, `batch`, `init`, `pair`, `sync`, `snapshot`, `rotate-key`, `reconcile`, `backup`, `export`, `import`. Run `kuramai help` for the full list of actions.
- **Explicit `--env test`**: mandatory for everything except `version`, `help`, and `meta`; `kuramai` never reads `KURAMAI_ENV` or `ENV`.
- **Structured output `--json`**: single JSON envelope (`protocol_version: 2`, `outcome: "ok"|"partial"|"error"`, `data`, `sync`, `error`). An `error` envelope has no `data` key. Prefer `--json` for assertions; also verify human text mode when checking formatting.
- **Deterministic exit codes**:
  - `0` is ok.
  - `1` is a runtime or business error. It includes an encrypted PDF without a password source (`PDF_PASSWORD_REQUIRED`) and a wrong PDF or bundle password (`PDF_WRONG_PASSWORD`, `BUNDLE_WRONG_PASSWORD`).
  - `2` is a usage or validation error. It includes a missing required flag and empty stdin on `--password-stdin` or `--passphrase-stdin` (`USAGE_ERROR`). `CORRUPT_RECOVERY_KEY` also exits `2`, although its category is `auth`.
  - `3` is `SYNC_DIVERGED`.
  - `4` is only `SYNC_AUTH_FAILED` (R2 rejected the credentials with 403).
  - `5` is `partial`: an earlier step took effect and a later one failed. Typical cases are a local write whose `--sync` failed, and `reconcile resolve` that failed after it saved at least one decision. Inspect the applied state (`status`, `tx get`, `reconcile show`) before any retry.
- **JSON and secret input**: commands that accept a JSON payload take `--input <path|->`. Commands that only name a target, such as `tx delete`, do not. Use `--stdin-file <path>` on `drive` for `--input -`, `--pair-string -`, `--recovery-key -`, `--password-stdin`, and `--passphrase-stdin`. It must name a regular file, so pipes and directories are rejected before the CLI runs. Without it, stdin is empty.
- **Optimistic concurrency**: `--expected-version <N>` on transaction and settings writes and on `batch apply` rejects stale writes with `VERSION_CONFLICT`. `reconcile commit` uses `--expected-session <id>` and `--expected-revision <id>` instead. `import`, `recurring generate`, and `rate fill` have neither.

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
2. **Capture action and resulting state**: record both the mutating command and a subsequent read-only view (`status`, `tx list`, `category list`, `snapshot list`, `view home`) proving persistence.
3. **Verify side effects**: check files written on disk (`test.db`, `.bak` pre-import backup, exported CSV without UTF-8 BOM, encrypted snapshot object under `$RUN_DIR/r2-objects/snapshots/`, local reconcile files under `$KURAMAI_DATA_DIR/reconcile/test/`).
4. **Verify dry-runs actually skip writes**: after `--preview` on `import simple-accounting` or `import prepared`, verify `status --env test --json` still reports the prior `ledger_version` and no `.bak` file was created.
5. **Never weaken a mapped journey**: if a precondition is missing, report the failure and document it in that feature's `Gotchas`.

## Cleanup

Always run cleanup after every verification run — including failed iterations — so scratch binaries, disposable SQLite ledgers, and fake R2 processes are never stranded:

```bash
.agents/skills/verify-kuramai/scripts/verify-kuramai.sh cleanup --run-dir "/tmp/kuramai-verify-<run-id>"
```

What `cleanup` does:

1. Requires `--run-dir` to be a direct child of `/tmp` named `kuramai-verify-<run-id>`. It rejects `..`, symbolic links, evidence directories, and directories without the `.kuramai-verify-run` marker, which `launch` writes as its last step. A launch in progress is therefore never deleted. If a launch was killed before it could roll back, its directory has no marker, so check that no launch is running and remove it by hand.
2. Takes the lock directory `/tmp/kuramai-verify-lock-<run-id>`, which `launch` also takes while it creates and completes a run, and stops when another process cleaned or relaunched the run in the meantime. The lock is removed on every exit. Only a process killed with `SIGKILL` leaves it behind, and the next command then times out after about 10 seconds and prints the path to remove.
3. If `$RUN_DIR/r2.pid` exists, verifies that PID's command line contains `$RUN_DIR` and terminates only that process (never kills by process name).
4. Checks again that `$EVIDENCE_DIR` is outside `$RUN_DIR`, and deletes nothing when this fails. Then it renames `$RUN_DIR` to `$RUN_DIR.removing.<pid>`, releases the lock, and deletes the renamed directory completely (binary, `-overlay` JSON, disposable SQLite DB, plain credstore files, fake R2 object store).
5. Never deletes `$EVIDENCE_DIR` and prints `EVIDENCE_PRESERVED=<path>` after confirming that the recorded directory still exists.

After cleanup, verify the proof directory still exists and contains the expected artifacts (`ls -la "$EVIDENCE_DIR"`).

## Helpers

The helpers are executable scripts shipped with this skill:

- [`.agents/skills/verify-kuramai/scripts/verify-kuramai.sh`](./scripts/verify-kuramai.sh) — lifecycle and harness driver:
  - `launch [--run-id <id>] [--seed] [--today YYYY-MM-DD] [--evidence-dir <dir>]`
  - `doctor --run-dir <dir>`
  - `drive --run-dir <dir> --label <name> [--stdin-file <path>] -- <kuramai args...>`
  - `r2-start --run-dir <dir> [--bucket <name>] [--access-key <id>]`
  - `r2-stop --run-dir <dir>`
  - `screens --run-dir <dir> [--pattern <subtest>]`
  - `cleanup --run-dir <dir>`
- [`.agents/skills/verify-kuramai/scripts/evidence.py`](./scripts/evidence.py) — Python 3 stdlib helper invoked by `verify-kuramai.sh` for the `protocol_version` check, the creation, isolation, and identity checks of `$EVIDENCE_DIR`, atomic transcript writes, and the atomic rename in `cleanup`.
- [`.agents/skills/verify-kuramai/scripts/r2fake_server.py`](./scripts/r2fake_server.py) — Python 3 stdlib local S3/R2 server invoked automatically by `verify-kuramai.sh r2-start` (ephemeral loopback port, SigV4 auth header check, `ListObjectsV2`, `If-None-Match: *` -> `412`).
