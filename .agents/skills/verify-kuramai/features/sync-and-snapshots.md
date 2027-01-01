# Sync and snapshot recovery

Sync and snapshot commands let a user initialize encrypted R2 credentials, pair another device, push and pull encrypted immutable snapshots, resolve a divergence between 2 devices, inspect and restore an earlier snapshot, and rotate the snapshot encryption key.

## Sub-features

- `sync-init` generates a snapshot encryption key, stores the R2 credentials, and returns a recovery key (`kuramai-key:v1:<payload>`).
- `sync-pair-show` prints the pairing string (`kuramai-pair:v1:<payload>`), plus a terminal QR code in text mode.
- `sync-pair-join` imports a pairing string on another device and pulls the cloud ledger.
- `sync-pair-remove` removes the credentials and keeps the local ledger.
- `sync-push` pulls, generates due recurring transactions, fills pending rates, and uploads a new snapshot.
- `sync-divergence` stops when both sides changed and resolves with `--resolve use-remote` or `--resolve force-push`.
- `snapshot-list` lists remote snapshots with sequence numbers, timestamps, sizes, and object keys.
- `snapshot-inspect` decrypts one snapshot and reports its schema version and transaction count without touching the ledger.
- `snapshot-restore` restores an earlier sequence and uploads it as the next sequence.
- `sync-rotate-key` rotates the encryption key, uploads a re-encrypted snapshot, and returns a new recovery key.

## How to get to it (user POV)

- Run `kuramai init --env test --endpoint <url> --bucket <name> --access-key <id> --secret-key <secret> [--json]`.
- Run `kuramai pair show --env test [--json]`.
- Run `kuramai pair join --env test --pair-string - [--json]` or `kuramai pair join --env test --input <path|-> [--json]`.
- Run `kuramai pair remove --env test [--json]`.
- Run `kuramai sync --env test [--resolve use-remote|force-push] [--json]`.
- Run `kuramai snapshot list --env test [--json]`.
- Run `kuramai snapshot inspect --env test --seq <N> [--recovery-key -] [--temp-dir <dir>] [--json]`.
- Run `kuramai snapshot restore --env test --seq <N> [--recovery-key -] [--json]`.
- Run `kuramai rotate-key --env test [--access-key <id> --secret-key <secret>] [--json]`.

## Driving it with verify-kuramai.sh

Preconditions:

- Launched WITHOUT `--seed`, so no pending foreign-currency transaction triggers an external exchange-rate call during `sync`. The shell is prepared as in [Driving conventions](./README.md#driving-conventions).
- The local R2 server is started with `r2-start`, and `doctor` reports `DOCTOR_OK`, `PROTOCOL_VERSION=2`, and `R2=up (...)`.
- A second device is launched without `--seed` and without its own R2 server. `B_DIR` and `B_EVIDENCE` name its directories.

  ```bash
  "$V" launch --run-id "$RUN_ID-b"
  B_DIR="/tmp/kuramai-verify-$RUN_ID-b"
  B_EVIDENCE="/tmp/kuramai-verify-evidence-$RUN_ID-b"
  RUN_DIRS+=("$B_DIR")
  "$V" doctor --run-dir "$B_DIR"
  ```

- **Initialize the credentials.** Exit code is `0`. `status` reports `paired: true` and `sync_status: "none"`.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label sync-01-init -- init --env test --endpoint "$(cat "$RUN_DIR/r2.url")" --bucket verify-bucket --access-key verify-access-key --secret-key verify-secret-key --json
  "$V" drive --run-dir "$RUN_DIR" --label sync-01-status -- status --env test --json
  jq -e '.data | (.key_id | type == "string" and test("^[0-9a-f]{16}$")) and (.recovery_key | type == "string" and test("^(kuramai-key:v1:)[A-Za-z0-9_-]{59}$"))' "$EVIDENCE_DIR/sync-01-init.json"
  jq -e '.data | .paired and .synced_seq == 0 and .sync_status == "none"' "$EVIDENCE_DIR/sync-01-status.json"
  jq -r '.data.recovery_key' "$EVIDENCE_DIR/sync-01-init.json" > "$RUN_DIR/original-key.txt"
  ```

- **Show the pairing string.** JSON mode returns `env` and `pair_string` without a QR code. Text mode prints a QR code above the same string, which is on its own line. The smallest QR code has 13 lines.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label sync-02-pair-show -- pair show --env test --json
  "$V" drive --run-dir "$RUN_DIR" --label sync-02-pair-show-text -- pair show --env test
  jq -e '.data.env == "test" and (.data | keys) == ["env", "pair_string"]' "$EVIDENCE_DIR/sync-02-pair-show.json"
  jq -r '.data.pair_string' "$EVIDENCE_DIR/sync-02-pair-show.json" > "$RUN_DIR/pair-string.txt"
  grep -q '^kuramai-pair:v1:' "$RUN_DIR/pair-string.txt"
  awk -v pair="$(cat "$RUN_DIR/pair-string.txt")" '
    /^--- stdout ---$/ { out = 1; next }
    /^--- stderr ---$/ { exit }
    out && $0 == pair { found = qr >= 13; exit }
    out && /█|▀|▄/ { qr++ }
    END { exit !found }
  ' "$EVIDENCE_DIR/sync-02-pair-show-text.txt"
  ```

- **Push the first snapshot with due recurring transactions.** The rule is due once, on 2020-01-01, so `sync` generates exactly 1 transaction before the upload, whatever today is. The account opens on the same day, because a rule cannot start before its account. Exit code is `0` with sequence 1, and 1 encrypted object exists.

  ```bash
  echo '{"id": "verify-rule", "kind": "expense", "subcategory_id": "lunch", "account_id": "cash", "payment_method": "cash", "item": "同步月費", "amount_milli": 99000, "freq": "monthly", "interval": 1, "month_days": [1], "start_date": "2020-01-01", "end_kind": "count", "end_count": 1}' > "$RUN_DIR/rule.json"
  "$V" drive --run-dir "$RUN_DIR" --label sync-03-account -- account add --env test --id cash --name 現金 --kind cash --opening-date 2020-01-01 --opening-amount-milli 1000000 --json
  "$V" drive --run-dir "$RUN_DIR" --label sync-03-rule -- recurring add --env test --input "$RUN_DIR/rule.json" --json
  "$V" drive --run-dir "$RUN_DIR" --label sync-03-sync -- sync --env test --json
  jq -e '.data | .generated_recurring == 1 and .filled_rates == 0 and .uploaded and .seq == 1' "$EVIDENCE_DIR/sync-03-sync.json"
  enc_count=$(find "$RUN_DIR/r2-objects/snapshots" -name '*.enc' | wc -l)
  test "$enc_count" -eq 1
  ```

- **Push a second snapshot with a write command.** `--sync` on a write uploads in the same call. Exit code is `0` and `sync.seq` is 2.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label sync-04-add-and-sync -- subcategory add --env test --id verify-late --category food --name 同步測試 --icon utensils --swatch 4 --sync --json
  jq -e '.sync.uploaded and .sync.seq == 2 and .sync.error == null' "$EVIDENCE_DIR/sync-04-add-and-sync.json"
  ```

- **List and inspect snapshots.** `snapshot list` shows sequences 1 and 2. `snapshot inspect` reports `user_version` 1 and leaves the ledger version alone. `--seq` is base-10 only, so `0x1` exits `2`.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label sync-05-list -- snapshot list --env test --json
  "$V" drive --run-dir "$RUN_DIR" --label sync-05-before -- status --env test --json
  "$V" drive --run-dir "$RUN_DIR" --label sync-05-inspect -- snapshot inspect --env test --seq 1 --json
  "$V" drive --run-dir "$RUN_DIR" --label sync-05-after -- status --env test --json
  expect_exit 2 "$V" drive --run-dir "$RUN_DIR" --label sync-05-bad-seq -- snapshot inspect --env test --seq 0x1 --json
  jq -e '[.data.snapshots[].seq] | sort == [1, 2]' "$EVIDENCE_DIR/sync-05-list.json"
  jq -se '.[1].data.seq == 1 and .[1].data.user_version == 1 and .[1].data.key_id == .[0].data.key_id and .[1].data.tx_count >= 1' "$EVIDENCE_DIR/sync-01-init.json" "$EVIDENCE_DIR/sync-05-inspect.json"
  jq -se '.[0].data.ledger_version == .[1].data.ledger_version' "$EVIDENCE_DIR/sync-05-before.json" "$EVIDENCE_DIR/sync-05-after.json"
  jq -e '.error.code == "USAGE_ERROR"' "$EVIDENCE_DIR/sync-05-bad-seq.json"
  ```

- **Join from the second device.** The pairing string goes through stdin. Exit code is `0`, and the second device has sequence 2 and the new subcategory.

  ```bash
  "$V" drive --run-dir "$B_DIR" --label sync-06-join --stdin-file "$RUN_DIR/pair-string.txt" -- pair join --env test --pair-string - --json
  "$V" drive --run-dir "$B_DIR" --label sync-06-subcategories -- subcategory list --env test --json
  jq -e '.sync.pull_updated and .sync.seq == 2' "$B_EVIDENCE/sync-06-join.json"
  jq -e 'any(.data.subcategories[]; .id == "verify-late")' "$B_EVIDENCE/sync-06-subcategories.json"
  ```

- **Create a divergence and adopt the cloud ledger.** Both devices write, and the second device uploads first. `sync` on the first device exits `3` with `SYNC_DIVERGED`, and `status` reports `"diverged"`. `--resolve use-remote` drops the local tag and returns to `"none"`.

  ```bash
  "$V" drive --run-dir "$B_DIR" --label sync-07-remote-tag -- tag add --env test --id from-b --name 第二台 --sync --json
  "$V" drive --run-dir "$RUN_DIR" --label sync-07-local-tag -- tag add --env test --id from-a --name 第一台 --json
  expect_exit 3 "$V" drive --run-dir "$RUN_DIR" --label sync-07-diverged -- sync --env test --json
  "$V" drive --run-dir "$RUN_DIR" --label sync-07-status -- status --env test --json
  "$V" drive --run-dir "$RUN_DIR" --label sync-07-use-remote -- sync --env test --resolve use-remote --json
  "$V" drive --run-dir "$RUN_DIR" --label sync-07-tags -- tag list --env test --json
  "$V" drive --run-dir "$RUN_DIR" --label sync-07-status-after -- status --env test --json
  jq -e '.error.code == "SYNC_DIVERGED" and .error.details.divergence.local_seq == 2 and .error.details.divergence.remote_seq == 3' "$EVIDENCE_DIR/sync-07-diverged.json"
  jq -e '.data.sync_status == "diverged"' "$EVIDENCE_DIR/sync-07-status.json"
  jq -e '.data | .pull_updated and .seq == 3' "$EVIDENCE_DIR/sync-07-use-remote.json"
  jq -e '[.data.tags[].id] | index("from-b") != null and index("from-a") == null' "$EVIDENCE_DIR/sync-07-tags.json"
  jq -e '.data.sync_status == "none"' "$EVIDENCE_DIR/sync-07-status-after.json"
  ```

- **Create a divergence and keep the local ledger.** `--resolve force-push` uploads the local ledger as sequence 5. The next `sync` on the second device adopts it.

  ```bash
  "$V" drive --run-dir "$B_DIR" --label sync-08-remote-tag -- tag add --env test --id from-b-2 --name 第二台再改 --sync --json
  "$V" drive --run-dir "$RUN_DIR" --label sync-08-local-tag -- tag add --env test --id from-a-2 --name 第一台再改 --json
  expect_exit 3 "$V" drive --run-dir "$RUN_DIR" --label sync-08-diverged -- sync --env test --json
  "$V" drive --run-dir "$RUN_DIR" --label sync-08-force-push -- sync --env test --resolve force-push --json
  "$V" drive --run-dir "$B_DIR" --label sync-08-sync -- sync --env test --json
  "$V" drive --run-dir "$B_DIR" --label sync-08-tags -- tag list --env test --json
  jq -e '.error.code == "SYNC_DIVERGED"' "$EVIDENCE_DIR/sync-08-diverged.json"
  jq -e '.data | .uploaded and .seq == 5' "$EVIDENCE_DIR/sync-08-force-push.json"
  jq -e '[.data.tags[].id] | index("from-a-2") != null and index("from-b-2") == null' "$B_EVIDENCE/sync-08-tags.json"
  ```

- **Restore sequence 1.** The restored ledger is uploaded as sequence 6, and the subcategory added after sequence 1 is gone.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label sync-09-restore -- snapshot restore --env test --seq 1 --json
  "$V" drive --run-dir "$RUN_DIR" --label sync-09-categories -- category list --env test --json
  jq -e '.data | .restored_seq == 1 and .seq == 6' "$EVIDENCE_DIR/sync-09-restore.json"
  jq -e 'all(.data.categories[].subcategories[]; .id != "verify-late")' "$EVIDENCE_DIR/sync-09-categories.json"
  ```

- **Rotate the encryption key.** Exit code is `0` with sequence 7, a new `key_id`, and a new recovery key.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label sync-10-rotate-key -- rotate-key --env test --json
  jq -se 'all(.[].data; (.key_id | type == "string" and test("^[0-9a-f]{16}$")) and (.recovery_key | type == "string" and test("^(kuramai-key:v1:)[A-Za-z0-9_-]{59}$"))) and .[1].data.seq == 7 and .[1].data.key_id != .[0].data.key_id and .[1].data.recovery_key != .[0].data.recovery_key' "$EVIDENCE_DIR/sync-01-init.json" "$EVIDENCE_DIR/sync-10-rotate-key.json"
  ```

- **Open an old snapshot with the original recovery key.** Without the key, `inspect` exits `1` with `RECOVERY_KEY_REQUIRED`. With `--recovery-key -` from stdin, `inspect` reads sequence 2, and `restore` uploads it as sequence 8.

  ```bash
  expect_exit 1 "$V" drive --run-dir "$RUN_DIR" --label sync-11-no-key -- snapshot inspect --env test --seq 2 --json
  "$V" drive --run-dir "$RUN_DIR" --label sync-11-inspect --stdin-file "$RUN_DIR/original-key.txt" -- snapshot inspect --env test --seq 2 --recovery-key - --json
  "$V" drive --run-dir "$RUN_DIR" --label sync-11-restore --stdin-file "$RUN_DIR/original-key.txt" -- snapshot restore --env test --seq 2 --recovery-key - --json
  jq -se '.[1].error.code == "RECOVERY_KEY_REQUIRED" and .[1].error.details.key_id == .[0].data.key_id' "$EVIDENCE_DIR/sync-01-init.json" "$EVIDENCE_DIR/sync-11-no-key.json"
  jq -e '.data.seq == 2' "$EVIDENCE_DIR/sync-11-inspect.json"
  jq -e '.data | .restored_seq == 2 and .seq == 8' "$EVIDENCE_DIR/sync-11-restore.json"
  ```

- **Confirm the healthy status.** A synced ledger reports `sync_status: "none"` and no pending change.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label sync-12-status -- status --env test --json
  jq -e '.data | .paired and .synced_seq == 8 and .pending_changes == 0 and .last_sync_at != null and .sync_status == "none"' "$EVIDENCE_DIR/sync-12-status.json"
  ```

- **Remove the pairing on the second device.** `status` reports `paired: false`, and the local ledger stays.

  ```bash
  "$V" drive --run-dir "$B_DIR" --label sync-13-remove -- pair remove --env test --json
  "$V" drive --run-dir "$B_DIR" --label sync-13-status -- status --env test --json
  jq -e '.data | (.paired | not) and .ledger_version > 0' "$B_EVIDENCE/sync-13-status.json"
  ```

## Gotchas

- `sync_status` has 4 values: `"none"` (healthy, also before the first sync), `"auth_failed_403"`, `"diverged"`, and `"unknown"`. There is no `"synced"` value. Prove a completed sync with `synced_seq`, `pending_changes == 0`, and `sync_status == "none"`.
- Never commit or paste real R2 endpoints, pairing strings, or recovery keys into repo files or PR descriptions: `cmd/check privacy-guard` rejects them. Transcripts in `$EVIDENCE_DIR` contain the run's own keys, so keep them under `/tmp`.
- Give pairing strings and recovery keys through stdin (`--pair-string -`, `--recovery-key -`). A literal value stays in the shell history.
- On Linux/macOS the `-overlay` stands in for DPAPI credential storage. Report that Windows DPAPI sealing was not exercised.
- `kuramai sync` fills pending foreign-currency rates from the external rate service, so a `--seed` ledger needs internet access here. A failure after a local change is reported as `partial` (exit `5`). Do not hide it.
- An empty ledger has default categories but no payment account. Add one before the first transaction or recurring rule.
- `sync` generates recurring transactions up to the real date of today in Taiwan. Do not assert an exact `generated_recurring` count for an open-ended rule. Use `end_kind: "count"` as above.
- `snapshot list` and `snapshot inspect` never open or create the local ledger.
- `--seq` accepts only base-10 positive integers.
- `rotate-key` requires `--access-key` and `--secret-key` together or not at all. Providing only one exits `2`.
- After `rotate-key`, `sync` on other devices exits `1` with `RECOVERY_KEY_REQUIRED` until they run `pair join` with a new pairing string. This needs a device without unpushed local changes. With such changes, `sync` finds the divergence first and exits `3` with `SYNC_DIVERGED`.
