# Sync and snapshot recovery

Sync and snapshot commands let a user initialize encrypted R2 sync credentials, generate a pairing string/QR code for iPhone, push and pull encrypted immutable snapshots, list and restore historical snapshots, and rotate the snapshot encryption key.

## Sub-features

- `sync-init` generates a snapshot encryption key, stores R2 credentials, and returns a recovery key (`kuramai-key:v1:<payload>`).
- `sync-pair` emits a pairing string (`kuramai-pair:v1:<payload>`) in JSON mode and a terminal QR code plus pairing string in text mode.
- `sync-push` encrypts and uploads a new snapshot sequence to R2 and updates `synced_seq` and `pending_changes`.
- `snapshots-list` lists remote snapshots with sequence numbers, timestamps, sizes, and object keys.
- `snapshots-restore` restores an earlier snapshot sequence and uploads it as the next sequence number.
- `sync-rotate-key` rotates the snapshot encryption key, uploads a re-encrypted snapshot, and returns a new recovery key.

## How to get to it (user POV)

- Run `kuramai init --env test --endpoint <url> --bucket <name> --access-key <id> --secret-key <secret> [--json]` in a terminal.
- Run `kuramai pair --env test [--json]` in a terminal.
- Run `kuramai sync --env test [--resolve use-remote|force-push] [--json]` in a terminal.
- Run `kuramai snapshots [list] --env test [--json]` in a terminal.
- Run `kuramai snapshots restore --env test --seq <N> [--recovery-key <key>] [--json]` in a terminal.
- Run `kuramai rotate-key --env test [--access-key <id> --secret-key <secret>] [--json]` in a terminal.

## Driving it with verify-kuramai.sh

Preconditions:

- Launched WITHOUT `--seed` (`verify-kuramai.sh launch --run-id "$RUN_ID"`) so no pending-fill foreign-currency transactions trigger external exchange-rate HTTP calls during `sync`.
- Local fake R2 started with `verify-kuramai.sh r2-start --run-dir "$RUN_DIR"` (reads `R2_URL=$(cat "$RUN_DIR/r2.url")`, bucket `verify-bucket`, access key `verify-access-key`).
- `verify-kuramai.sh doctor --run-dir "$RUN_DIR"` reports `DOCTOR_OK` and `R2=up (...)`.

- **Initialize test credentials.** Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "sync-01-init" -- init --env test --endpoint "$R2_URL" --bucket "verify-bucket" --access-key "verify-access-key" --secret-key "verify-secret-key" --json`. Exit code is `0`; JSON has `data.key_id` and `data.recovery_key` starting with `kuramai-key:v1:`. Save `ORIG_RECOVERY=$(jq -r '.data.recovery_key' "$EVIDENCE_DIR/sync-01-init.json")`.
- **Generate pairing string.** Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "sync-02-pair" -- pair --env test --json`. Exit code is `0`; `data.pair_string` starts with `kuramai-pair:v1:`.
- **Create initial local state and push first encrypted snapshot.** Add a baseline subcategory via `categories add --env test --category "飲食" --name "基準測試" --icon "coffee" --swatch 1 --json` (label `sync-03-baseline`), then run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "sync-04-sync-1" -- sync --env test --json`. Exit code is `0`; `data.uploaded == true`, `data.seq == 1`, and an encrypted file appears under `$RUN_DIR/r2-objects/snapshots/`.
- **Mutate locally and push second snapshot.** Add a second subcategory via `categories add --env test --category "飲食" --name "同步測試" --icon "utensils" --swatch 4 --sync --json` (label `sync-05-add-and-sync`). Exit code is `0`; `sync.uploaded == true` and `sync.seq == 2`.
- **List remote snapshots.** Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "sync-06-snapshots-list" -- snapshots list --env test --json`. Exit code is `0`; `data.snapshots` contains sequences `1` and `2`.
- **Restore snapshot seq 1.** Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "sync-07-restore" -- snapshots restore --env test --seq 1 --json`. Exit code is `0`; `data.restored_seq == 1` and `data.seq == 3`. Confirm via `categories list --env test --json` (label `sync-08-categories-after-restore`) that `基準測試` remains while `同步測試` is no longer present.
- **Rotate snapshot encryption key.** Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "sync-09-rotate-key" -- rotate-key --env test --json`. Exit code is `0`; `data.seq == 4`, `data.key_id` changed, and a new `data.recovery_key` is returned.
- **Confirm final synced status.** Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "sync-10-status-final" -- status --env test --json`. Exit code is `0`; `data.paired == true`, `data.synced_seq == 4`, `data.pending_changes == 0`, and `data.sync_status == "synced"`.

## Gotchas

- Never commit or paste real R2 endpoints, pairing strings, or recovery keys into repo files or PR descriptions: `cmd/check privacy-guard` rejects them. Keep all transcripts in `$EVIDENCE_DIR` under `/tmp`.
- On Linux/macOS, `verify-kuramai.sh launch` uses the `cliproto/testdata/plain_creds.go` `-overlay` because `sync.NewDPAPICredStore` is Windows-only. Report that Windows DPAPI sealing was not exercised when proving on Linux.
- `kuramai sync` also attempts to fill pending foreign-currency rates (`FillPendingRates`) using the external rate fetcher if the seeded ledger contains pending-fill transactions; if offline or rate fetch fails, sync still reports partial/error status honestly — do not silence it. On a ledger with no pending-fill transactions (or empty/imported ledger), sync does not hit external rate endpoints.
- Restoring a snapshot encrypted under an old key after `rotate-key` requires passing `--recovery-key "$ORIG_RECOVERY"`.
- `rotate-key` requires `--access-key` and `--secret-key` to be provided together or omitted together; providing only one exits `2`.
