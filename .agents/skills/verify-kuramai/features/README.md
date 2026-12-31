# Kuramai verification map

This directory is the maintained source for verifying the user-facing behavior of Kuramai. Read this index before driving the app, then follow the matching feature file as the recipe.

## Baseline preconditions

- Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh launch --run-id <id>` (with `--seed --today 2026-11-12` for populated-ledger journeys, or without `--seed` for empty-ledger import journeys).
- Confirm `verify-kuramai.sh doctor --run-dir /tmp/kuramai-verify-<id>` prints `DOCTOR_OK`, the expected `verify-<sha>` version, `ENV=test`, and isolated `DATA_DIR` and `EVIDENCE_DIR`.
- Never pass `--env prod` during verification, and never drive a data directory that was not created by the current verification run.
- Start the local fake R2 server (`verify-kuramai.sh r2-start --run-dir /tmp/kuramai-verify-<id>`) only for journeys that exercise R2 pairing, sync, snapshots, or key rotation.

## Driving conventions

- Start every recipe from its stated preconditions (seeded vs empty ledger).
- Invoke the compiled CLI only through `verify-kuramai.sh drive --run-dir "$RUN_DIR" --label <step> -- <args...>`.
- Treat every command and flag as literal. Always pass `--env test` explicitly; `kuramai` ignores environment variables for environment selection.
- Prefer `--json` for structured assertions (`protocol_version == 1`, `outcome`, `data`, `sync`, `error`, and exit code), and exercise text mode when verifying human output.
- Render iPhone screens through `verify-kuramai.sh screens --run-dir "$RUN_DIR" [--pattern <subtest>]` and inspect the resulting PNGs against `DESIGN.md`.
- Always run `verify-kuramai.sh cleanup --run-dir "$RUN_DIR"` after each run (including failed runs); cleanup removes `$RUN_DIR` and stops any run-owned fake R2 process without touching `$EVIDENCE_DIR`.

## Proof and skip reporting

- Capture both the mutating command and a read-only follow-up command (`status`, `list`, `categories list`, `snapshots list`) proving persisted state.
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

- [Query ledger and manage categories](./query-and-categories.md) covers `status`, `list`, `categories list`, `categories add` (flag and `--input` modes), optimistic version checking, and persistence proof.
- [Import historical transactions](./import-ledger.md) covers `import simple-accounting` and `import prepared` preview checks, atomic import into the archived「簡單記帳」account, backup creation, and non-empty ledger refusal.
- [Export CSV and backup database](./export-and-backup.md) covers `export csv` (UTF-8 without BOM, 12 columns) and `backup` (full SQLite `.db` snapshot) with file-level verification.
- [Sync and snapshot recovery](./sync-and-snapshots.md) covers `init`, `pair`, `sync`, `snapshots list`, `snapshots restore`, and `rotate-key` against an isolated local R2 server.
- [iPhone app screens and visual flows](./ios-screens.md) covers headless `app/ios` still PNGs, 5-frame motion strips, and targeted `ui.NewTester` interaction verification against `DESIGN.md`.
