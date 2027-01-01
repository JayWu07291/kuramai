# Export CSV and back up data

Export and backup let a user produce a 12-column UTF-8 (without BOM) transaction CSV for external analysis, a full SQLite `.db` backup of the ledger, and an encrypted bundle of the local reconcile data for moving to another computer.

## Sub-features

- `export-csv` writes all exportable transactions to a 12-column CSV and reports the row count and `ledger_version`.
- `backup-db` writes a consistent SQLite copy with mode `0600` and reports its size and `ledger_version`.
- `backup-local` also writes an encrypted bundle with nicknames, statement profiles, and reconcile history.
- `backup-local-exclusions` leaves open sessions (`sessions/`) and saved PDF passwords (`passwords.sealed`) out of the bundle.
- `restore-local` restores the bundle without touching the ledger, and refuses to overwrite existing data without `--replace`.
- `restore-local-replace` replaces the local data, drops open sessions, and keeps the destination's `passwords.sealed`.

## How to get to it (user POV)

- Run `kuramai export csv --env test --out <path> [--json]`.
- Run `kuramai backup --env test --out <path> [--json]`.
- Run `kuramai backup --env test --out <path> --include-local <path> --passphrase-stdin [--json]`.
- Run `kuramai backup restore-local --env test --in <path> --passphrase-stdin [--replace] [--json]`.

## Driving it with verify-kuramai.sh

Preconditions:

- Launched with `--seed --today 2026-11-12`, and the shell prepared as in [Driving conventions](./README.md#driving-conventions).
- `doctor` reports `DOCTOR_OK`, `PROTOCOL_VERSION=2`, and `LEDGER_VERSION` > 0.
- `$EVIDENCE_DIR/artifacts` exists, and a second empty device is launched as the restore target.

  ```bash
  mkdir -p "$EVIDENCE_DIR/artifacts"
  "$V" launch --run-id "$RUN_ID-b"
  B_DIR="/tmp/kuramai-verify-$RUN_ID-b"
  B_EVIDENCE="/tmp/kuramai-verify-evidence-$RUN_ID-b"
  RUN_DIRS+=("$B_DIR")
  "$V" doctor --run-dir "$B_DIR"
  "$V" drive --run-dir "$RUN_DIR" --label export-00-status -- status --env test --json
  ```

- **Export transactions to CSV.** Exit code is `0`, `data.count` > 0, and `data.ledger_version` matches `status`.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label export-01-csv -- export csv --env test --out "$EVIDENCE_DIR/artifacts/transactions.csv" --json
  jq -se '.[1].data.count > 0 and .[1].data.ledger_version == .[0].data.ledger_version' "$EVIDENCE_DIR/export-00-status.json" "$EVIDENCE_DIR/export-01-csv.json"
  ```

- **Check encoding, header, and row count.** The file has no BOM, the 12 expected columns, 12 columns in every record, and exactly `data.count` records.

  ```bash
  python3 -E - "$EVIDENCE_DIR/artifacts/transactions.csv" "$(jq '.data.count' "$EVIDENCE_DIR/export-01-csv.json")" <<'PY'
  import csv
  import io
  import pathlib
  import sys

  raw = pathlib.Path(sys.argv[1]).read_bytes()
  rows = list(csv.reader(io.StringIO(raw.decode("utf-8"), newline="")))
  header = ["交易日", "類型", "主類別", "子類別", "店家", "品項", "台幣金額", "原幣金額", "幣別", "付款帳戶", "標籤", "備註"]
  if raw.startswith(b"\xef\xbb\xbf"):
      raise SystemExit("CSV starts with a BOM")
  if not rows or rows[0] != header:
      raise SystemExit(f"unexpected CSV header: {rows[:1]}")
  for number, row in enumerate(rows[1:], start=1):
      if len(row) != 12:
          raise SystemExit(f"CSV record {number} has {len(row)} columns, want 12")
  if len(rows) != int(sys.argv[2]) + 1:
      raise SystemExit(f"CSV has {len(rows) - 1} records, want {sys.argv[2]}")
  PY
  ```

- **Create a SQLite backup.** The file starts with the SQLite header, its size equals `data.size_bytes`, and a second device opens it at the same `ledger_version`.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label export-02-backup -- backup --env test --out "$EVIDENCE_DIR/artifacts/backup.db" --json
  test "$(head -c 15 "$EVIDENCE_DIR/artifacts/backup.db")" = "SQLite format 3"
  test "$(wc -c < "$EVIDENCE_DIR/artifacts/backup.db")" -eq "$(jq '.data.size_bytes' "$EVIDENCE_DIR/export-02-backup.json")"
  cp "$EVIDENCE_DIR/artifacts/backup.db" "$B_DIR/appdata/kuramai/test.db"
  "$V" drive --run-dir "$B_DIR" --label export-02-open -- status --env test --json
  jq -se '.[0].data.ledger_version == .[1].data.ledger_version and .[1].data.ledger_version == .[2].data.ledger_version' "$EVIDENCE_DIR/export-00-status.json" "$EVIDENCE_DIR/export-02-backup.json" "$B_EVIDENCE/export-02-open.json"
  ```

- **Prepare local reconcile data.** Save a nickname, a profile, and a PDF password, commit one statement, and leave another one open, so every kind of local file exists. The committed line is ignored, so the ledger version does not change.

  ```bash
  printf '%s' '範例密碼' > "$RUN_DIR/pdf-password.txt"
  echo '{"id": "roommate", "nickname": "室友", "patterns": ["王○明"]}' > "$RUN_DIR/nickname.json"
  echo '{"id": "sample-pdf", "name": "範例銀行", "format": "pdf", "account_id": "bank", "date_format": "yyy/mm/dd", "columns": {"date": "交易日期", "description": "摘要", "debit": "支出金額", "credit": "存入金額", "balance": "餘額", "note": "附註"}}' > "$RUN_DIR/profile.json"
  echo '{"schema_version": 1, "account_id": "bank", "lines": [{"date": "2026-11-07", "description": "已對帳明細", "amount_milli": -7000}]}' > "$RUN_DIR/committed.json"
  echo '{"schema_version": 1, "account_id": "bank", "lines": [{"date": "2026-11-08", "description": "測試明細", "amount_milli": -61000}]}' > "$RUN_DIR/statement.json"
  "$V" drive --run-dir "$RUN_DIR" --label export-03-nickname -- reconcile nickname set --env test --input "$RUN_DIR/nickname.json" --json
  "$V" drive --run-dir "$RUN_DIR" --label export-03-profile -- reconcile profile set --env test --input "$RUN_DIR/profile.json" --json
  "$V" drive --run-dir "$RUN_DIR" --label export-03-password --stdin-file "$RUN_DIR/pdf-password.txt" -- reconcile password set --env test --profile sample-pdf --account bank --password-stdin --json
  "$V" drive --run-dir "$RUN_DIR" --label export-03-history-start -- reconcile start --env test --account bank --file "$RUN_DIR/committed.json" --json
  jq -e '.data.counts | .total == 1 and .already_committed == 0' "$EVIDENCE_DIR/export-03-history-start.json"
  jq '.data | {session_id, revision_id, resolutions: [{item_id: .items[0].id, action: "ignore"}]}' "$EVIDENCE_DIR/export-03-history-start.json" > "$RUN_DIR/resolve.json"
  "$V" drive --run-dir "$RUN_DIR" --label export-03-history-resolve -- reconcile resolve --env test --account bank --input "$RUN_DIR/resolve.json" --json
  "$V" drive --run-dir "$RUN_DIR" --label export-03-history-commit -- reconcile commit --env test --account bank --json
  jq -e '.data.session_closed' "$EVIDENCE_DIR/export-03-history-commit.json"
  "$V" drive --run-dir "$RUN_DIR" --label export-03-session -- reconcile start --env test --account bank --file "$RUN_DIR/statement.json" --json
  test -s "$KURAMAI_DATA_DIR/reconcile/test/passwords.sealed"
  test -n "$(ls "$KURAMAI_DATA_DIR/reconcile/test/history")"
  test -n "$(ls "$KURAMAI_DATA_DIR/reconcile/test/sessions")"
  ```

- **Write the ledger backup and the encrypted bundle together.** Exit code is `0`, `local_size_bytes` equals the file size, and the bundle contains no readable name.

  ```bash
  printf '%s' '備份用的長密碼' > "$RUN_DIR/passphrase.txt"
  "$V" drive --run-dir "$RUN_DIR" --label export-04-bundle --stdin-file "$RUN_DIR/passphrase.txt" -- backup --env test --out "$EVIDENCE_DIR/artifacts/with-local.db" --include-local "$EVIDENCE_DIR/artifacts/local.bundle" --passphrase-stdin --json
  test "$(wc -c < "$EVIDENCE_DIR/artifacts/local.bundle")" -eq "$(jq '.data.local_size_bytes' "$EVIDENCE_DIR/export-04-bundle.json")"
  expect_exit 1 grep -laE '王○明|室友|nicknames' "$EVIDENCE_DIR/artifacts/local.bundle"
  ```

- **Reject a wrong passphrase.** Exit code is `1` with `BUNDLE_WRONG_PASSWORD`, and the second device still has no nickname file.

  ```bash
  echo wrong > "$RUN_DIR/wrong-passphrase.txt"
  expect_exit 1 "$V" drive --run-dir "$B_DIR" --label export-05-wrong --stdin-file "$RUN_DIR/wrong-passphrase.txt" -- backup restore-local --env test --in "$EVIDENCE_DIR/artifacts/local.bundle" --passphrase-stdin --json
  jq -e '.error.code == "BUNDLE_WRONG_PASSWORD"' "$B_EVIDENCE/export-05-wrong.json"
  test ! -e "$B_DIR/appdata/kuramai/reconcile/test/nicknames.json"
  ```

- **Restore on the second device.** The nickname and profile arrive. The open session and the saved password do not.

  ```bash
  "$V" drive --run-dir "$B_DIR" --label export-06-restore --stdin-file "$RUN_DIR/passphrase.txt" -- backup restore-local --env test --in "$EVIDENCE_DIR/artifacts/local.bundle" --passphrase-stdin --json
  "$V" drive --run-dir "$B_DIR" --label export-06-nicknames -- reconcile nickname list --env test --json
  "$V" drive --run-dir "$B_DIR" --label export-06-profiles -- reconcile profile list --env test --json
  "$V" drive --run-dir "$B_DIR" --label export-06-passwords -- reconcile password list --env test --json
  expect_exit 1 "$V" drive --run-dir "$B_DIR" --label export-06-session -- reconcile show --env test --account bank --json
  jq -e '[.data.nicknames[].id] == ["roommate"]' "$B_EVIDENCE/export-06-nicknames.json"
  jq -e '[.data.profiles[].id] == ["sample-pdf"]' "$B_EVIDENCE/export-06-profiles.json"
  jq -e '.data.passwords == []' "$B_EVIDENCE/export-06-passwords.json"
  jq -e '.error.code == "NOT_FOUND"' "$B_EVIDENCE/export-06-session.json"
  test ! -e "$B_DIR/appdata/kuramai/reconcile/test/passwords.sealed"
  matches=$(find "$B_DIR/appdata/kuramai/reconcile/test" -path '*/sessions/*')
  test -z "$matches"
  ```

- **Prove that the history arrived.** The second device starts the statement that the first device committed. Its only line is reported as `already_committed`.

  ```bash
  "$V" drive --run-dir "$B_DIR" --label export-06-history -- reconcile start --env test --account bank --file "$RUN_DIR/committed.json" --json
  jq -e '.data.counts | .total == 0 and .already_committed == 1' "$B_EVIDENCE/export-06-history.json"
  ```

- **Refuse to overwrite without `--replace`.** On the first device, exit code is `1` with `RECONCILE_DATA_EXISTS`, and the open session is still there.

  ```bash
  expect_exit 1 "$V" drive --run-dir "$RUN_DIR" --label export-07-exists --stdin-file "$RUN_DIR/passphrase.txt" -- backup restore-local --env test --in "$EVIDENCE_DIR/artifacts/local.bundle" --passphrase-stdin --json
  "$V" drive --run-dir "$RUN_DIR" --label export-07-session -- reconcile show --env test --account bank --json
  jq -e '.error.code == "RECONCILE_DATA_EXISTS"' "$EVIDENCE_DIR/export-07-exists.json"
  ```

- **Replace the local data.** `passwords.sealed` stays byte-identical and usable, the open session is gone, and the ledger version is unchanged.

  ```bash
  cp "$KURAMAI_DATA_DIR/reconcile/test/passwords.sealed" "$RUN_DIR/passwords.before"
  "$V" drive --run-dir "$RUN_DIR" --label export-08-replace --stdin-file "$RUN_DIR/passphrase.txt" -- backup restore-local --env test --in "$EVIDENCE_DIR/artifacts/local.bundle" --passphrase-stdin --replace --json
  expect_exit 1 "$V" drive --run-dir "$RUN_DIR" --label export-08-session -- reconcile show --env test --account bank --json
  "$V" drive --run-dir "$RUN_DIR" --label export-08-passwords -- reconcile password list --env test --json
  "$V" drive --run-dir "$RUN_DIR" --label export-08-status -- status --env test --json
  cmp "$RUN_DIR/passwords.before" "$KURAMAI_DATA_DIR/reconcile/test/passwords.sealed"
  jq -e '.error.code == "NOT_FOUND"' "$EVIDENCE_DIR/export-08-session.json"
  jq -e '.data.passwords == [{profile_id: "sample-pdf", account_id: "bank", usable: true}]' "$EVIDENCE_DIR/export-08-passwords.json"
  jq -se '.[0].data.ledger_version == .[1].data.ledger_version' "$EVIDENCE_DIR/export-00-status.json" "$EVIDENCE_DIR/export-08-status.json"
  ```

## Gotchas

- Keep every `.db` backup, CSV, and bundle outside the Git working tree. Write outputs to `$EVIDENCE_DIR/artifacts` or `$RUN_DIR`. `cmd/check privacy-guard` scans only tracked files and untracked files that `.gitignore` does not cover. `.gitignore` covers `*.db`, so the guard reports a `.db` file only after someone forces it into Git.
- `backup` refuses targets inside the kuramai data directory, symbolic links, and directories with `UNSAFE_PATH` (exit `1`).
- `--include-local` and `--passphrase-stdin` must be given together, and the 2 output paths must differ. Otherwise `backup` exits `2`.
- The bundle is bound to its environment. Restoring a `test` bundle with another `--env` fails with `ENV_MISMATCH`.
- `backup restore-local` restores only reconcile data. Restore the ledger with the `.db` file or from a snapshot.
- `export csv` and `backup` require `--out <path>` and exit `2` without it. `export` supports only `csv`.
- CSV files may contain multi-line notes. Count rows with a real CSV parser, not with `wc -l`.
