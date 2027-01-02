# Kuramai verification map

This directory is the maintained source for verifying the user-facing behavior of Kuramai. Read this index before driving the app, then follow the matching feature file as the recipe.

## Baseline preconditions

- Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh launch --run-id <id>` (with `--seed --today 2026-11-12` for populated-ledger journeys, or without `--seed` for empty-ledger import journeys).
- Confirm `verify-kuramai.sh doctor --run-dir /tmp/kuramai-verify-<id>` prints `DOCTOR_OK`, the expected `verify-<sha>` version, `PROTOCOL_VERSION=2`, `ENV=test`, and isolated `DATA_DIR` and `EVIDENCE_DIR`.
- Never pass `--env prod` during verification, and never drive a data directory that was not created by the current verification run.
- Start the local fake R2 server (`verify-kuramai.sh r2-start --run-dir /tmp/kuramai-verify-<id>`) only for journeys that exercise R2 pairing, sync, snapshots, key rotation, or `reconcile commit --sync`.

## Driving conventions

- Start every recipe from its stated preconditions (seeded vs empty ledger).
- Run each recipe as one `bash` script from the repository root: this setup first, then the code blocks of the feature file. The `EXIT` trap removes every run in `RUN_DIRS` when the script ends, so splitting a recipe over several shells loses its run. `env.sh` provides `RUN_DIR`, `EVIDENCE_DIR`, and `KURAMAI_DATA_DIR`.

  ```bash
  set -euo pipefail
  V="$PWD/.agents/skills/verify-kuramai/scripts/verify-kuramai.sh"
  RUN_ID="verify-$(date -u +%Y%m%dT%H%M%SZ)-$$"
  RUN_DIRS=()

  expect_exit() { local want="$1" rc=0; shift; "$@" || rc=$?; test "$rc" -eq "$want"; }

  cleanup_runs() {
    local rc=$? dir
    trap - EXIT
    for dir in ${RUN_DIRS[@]+"${RUN_DIRS[@]}"}; do
      "$V" cleanup --run-dir "$dir" || { test "$rc" -ne 0 || rc=1; }
    done
    exit "$rc"
  }
  trap cleanup_runs EXIT

  "$V" launch --run-id "$RUN_ID"       # seeded recipes: append --seed --today 2026-11-12
  RUN_DIRS+=("/tmp/kuramai-verify-$RUN_ID")
  . "/tmp/kuramai-verify-$RUN_ID/env.sh"
  "$V" r2-start --run-dir "$RUN_DIR"   # only when the recipe needs R2
  "$V" doctor --run-dir "$RUN_DIR"
  ```

- Prepend only the setup block above to a feature file. The next block is a syntax reference for a second device, not part of the setup. The feature files that need device B already launch it themselves, and launching the same run ID twice fails:

  ```bash
  "$V" launch --run-id "$RUN_ID-b"
  B_DIR="/tmp/kuramai-verify-$RUN_ID-b"
  B_EVIDENCE="/tmp/kuramai-verify-evidence-$RUN_ID-b"
  RUN_DIRS+=("$B_DIR")
  "$V" doctor --run-dir "$B_DIR"
  ```

- Run the code blocks of a feature file in order. `jq -e` and `test` lines are the assertions. `expect_exit N <command>` marks a command that must fail with exit code N, and it also fails when the command exits `0`. `expect_exit 1 grep ...` proves that a text is absent, because `grep` exits `1` for no match and `2` for an error.
- Invoke the compiled CLI only through `"$V" drive --run-dir "$RUN_DIR" --label <step> -- <args...>`.
- Treat every command and flag as literal. Always pass `--env test` explicitly; `kuramai` ignores environment variables for environment selection.
- Pass every stdin input (`--input -`, `--pair-string -`, `--recovery-key -`, `--password-stdin`, `--passphrase-stdin`) through `drive --stdin-file <path>`. Without it, stdin is empty. Transcripts record arguments but not stdin, so secrets belong there.
- Prefer `--json` for structured assertions (`protocol_version == 2`, `outcome`, `data`, `sync`, `error`, and exit code), and exercise text mode when verifying human output.
- Drive the live headless app through `verify-kuramai.sh gui-start`, `gui-drive`, and `gui-stop` when a journey must go from a tap to the ledger. Check the ledger with `drive` afterwards.
- Render iPhone screens through `verify-kuramai.sh screens --run-dir "$RUN_DIR" [--pattern <subtest>]` and inspect the resulting PNGs against `DESIGN.md`.
- The `cleanup_runs` trap cleans up after each run, including failed runs, and keeps the original exit code. Without the trap, run `verify-kuramai.sh cleanup --run-dir "$RUN_DIR"` yourself. Cleanup removes `$RUN_DIR` and stops any run-owned GUI or fake R2 process without touching `$EVIDENCE_DIR`.

## Proof and skip reporting

- Capture both the mutating command and a read-only follow-up command (`status`, `tx list`, `category list`, `snapshot list`, `view home`) proving persisted state.
- Verify on-disk side effects alongside stdout (SQLite `test.db`, `.bak` pre-import backup, exported UTF-8 no-BOM CSV, encrypted snapshot objects under `$RUN_DIR/r2-objects/snapshots/`).
- For dry-run paths (`--preview`), prove no mutation occurred by comparing `ledger_version` before and after and verifying no `.bak` file was created.
- Record the feature ID, sub-feature ID, and entry point used with every proof artifact.
- Report any unreachable path with the attempted command and the unmet precondition. Do not claim a skipped entry point (such as physical iPhone SideStore/Keychain or Windows DPAPI when running on Linux) was verified through a stand-in.

## Feature entry contract

Each feature file starts with an H1 title and one paragraph describing the user-visible behavior. It then uses exactly four H2 sections in this order.

1. `Sub-features` lists short IDs with one line for each behavior.
2. `How to get to it (user POV)` lists every user entry point.
3. `Driving it with verify-kuramai.sh` starts with `Preconditions:` and uses labeled bullets that pair each user action with an exact command and observable result.
4. `Gotchas` lists traps that can waste or invalidate a verification run.

Keep implementation internals out of the map. Name only user paths, stable handles, required state, commands, and observable proof.

## Features

- [Query the ledger and manage transactions and settings](./query-and-categories.md) covers `meta`, `status`, `tx`, `account`, `category`, `subcategory`, `merchant`, `tag`, `budget`, `recurring`, and `rate`, with optimistic version checking and persistence proof.
- [Composite views and atomic batch writes](./view-and-batch.md) covers the 6 `view` commands at one `ledger_version`, and `batch apply` with commit, rollback, and version conflict.
- [Reconcile a bank statement locally](./reconcile.md) covers `reconcile` profiles, passwords, nicknames, sessions, all 5 decisions, the balance assertion, and the privacy of the decrypted R2 snapshot.
- [Import historical transactions](./import-ledger.md) covers `import simple-accounting` and `import prepared` preview checks, atomic import into the archived「簡單記帳」account, backup creation, and non-empty ledger refusal.
- [Export CSV and back up data](./export-and-backup.md) covers `export csv` (UTF-8 without BOM, 12 columns), `backup` (full SQLite `.db` snapshot), and the encrypted local bundle with `--include-local` and `backup restore-local`.
- [Sync and snapshot recovery](./sync-and-snapshots.md) covers `init`, `pair show|join|remove`, `sync` with both `--resolve` choices, `snapshot list|inspect|restore`, and `rotate-key` against an isolated local R2 server.
- [iPhone app screens and visual flows](./ios-screens.md) covers headless `app/ios` still PNGs, 5-frame motion strips, the live headless app on the run's ledger, and targeted `ui.NewTester` interaction verification against `DESIGN.md`.
