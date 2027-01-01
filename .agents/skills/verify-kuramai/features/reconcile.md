# Reconcile a bank statement locally

Reconciliation lets a user compare one payment account with a bank statement file on their own computer, decide each open line, and commit all decisions as one write. Real counterparty names never leave the local reconcile files: the ledger and the R2 snapshot only carry nicknames.

## Sub-features

- `reconcile-profile` saves, lists, tests, and deletes the column rules of a statement.
- `reconcile-password` saves, lists, and deletes a PDF password that is sealed on this computer.
- `reconcile-unmapped` blocks a statement with an unknown person and reports only a count unless `--show-unmapped` is given.
- `reconcile-nickname` maps real or masked names to a nickname and previews the result.
- `reconcile-start-show` matches statement lines with the ledger and shows the open session.
- `reconcile-resolve` decides a line with `match`, `adjust_amount`, `settle_fx`, `backfill`, or `ignore`.
- `reconcile-balance` blocks a commit whose book balance differs from the statement's ending balance.
- `reconcile-refresh-commit` detects a changed ledger, re-matches, commits once, and uploads.
- `reconcile-abort` drops the open session without touching the ledger.
- `reconcile-dedup` skips lines that an earlier statement already committed.
- `reconcile-privacy` proves that the decrypted R2 snapshot has the original schema and no real name.

## How to get to it (user POV)

- Run `kuramai reconcile profile set --env test --input <path|-> [--json]`, `profile list`, `profile test --profile <id> --file <path> [--password-stdin | --use-saved-password]`, or `profile delete --id <id>`.
- Run `kuramai reconcile password set --env test --profile <id> --account <id> --password-stdin [--json]`, `password list`, or `password delete --profile <id>`.
- Run `kuramai reconcile nickname set --env test --input <path|-> [--json]`, `nickname list`, `nickname test --input <path|->`, or `nickname delete --id <id>`.
- Run `kuramai reconcile start --env test --account <id> --file <path> [--format json|csv|pdf] [--profile <id>] [--password-stdin | --use-saved-password] [--show-unmapped] [--sync] [--json]`.
- Run `kuramai reconcile show --env test --account <id> [--json]` or `kuramai reconcile abort --env test --account <id> [--json]`.
- Run `kuramai reconcile resolve --env test --account <id> --input <path|-> [--json]`.
- Run `kuramai reconcile refresh --env test --account <id> [--sync] [--json]`.
- Run `kuramai reconcile commit --env test --account <id> [--expected-session <id>] [--expected-revision <id>] [--allow-balance-mismatch] [--offline] [--rate <currency>:<YYYY-MM-DD>=<rate>] [--sync] [--json]`.

## Driving it with verify-kuramai.sh

Preconditions:

- Launched WITHOUT `--seed`, the shell prepared as in [Driving conventions](./README.md#driving-conventions), and the local R2 server started with `r2-start`.
- `doctor` reports `DOCTOR_OK`, `PROTOCOL_VERSION=2`, `LEDGER_VERSION=0`, and `R2=up (...)`.
- The statement is `cliproto/testdata/synthetic-statement-aes256.pdf`. It is synthetic, its password is `範例密碼`, and it holds 3 outflows of 2026-11 (`line-001` 180 on 11-05, `line-002` 215 on 11-06, `line-003` 500 to `王○明` on 11-08) and an ending balance of 9,105 on 2026-11-30.
- On Linux, `reconcile password` runs against the `-overlay` stand-in for DPAPI. Report real DPAPI sealing as not exercised.

- **Create the matching ledger.** Account `bank` opens with 10,000. `market` matches `line-001`. `abroad` is a JPY estimate of 210, so `is_estimate` is `true`.

  ```bash
  PDF=cliproto/testdata/synthetic-statement-aes256.pdf
  printf '%s' '範例密碼' > "$RUN_DIR/pdf-password.txt"
  "$V" drive --run-dir "$RUN_DIR" --label rec-01-init -- init --env test --endpoint "$(cat "$RUN_DIR/r2.url")" --bucket verify-bucket --access-key verify-access-key --secret-key verify-secret-key --json
  "$V" drive --run-dir "$RUN_DIR" --label rec-01-account -- account add --env test --id bank --name 範例銀行 --kind bank --opening-date 2026-11-01 --opening-amount-milli 10000000 --json
  cat > "$RUN_DIR/ledger.json" <<'JSON'
  {"operations": [
    {"op": "tx_add", "input": {"id": "market", "kind": "expense", "date": "2026-11-05", "item": "超市", "subcategory_id": "lunch", "account_id": "bank", "payment_method": "card", "amount_milli": 180000}},
    {"op": "tx_add", "input": {"id": "abroad", "kind": "expense", "date": "2026-11-06", "item": "國外午餐", "subcategory_id": "lunch", "account_id": "bank", "payment_method": "card", "currency": "JPY", "amount_milli": 1000000}}
  ]}
  JSON
  "$V" drive --run-dir "$RUN_DIR" --label rec-01-ledger -- batch apply --env test --input "$RUN_DIR/ledger.json" --rate JPY:2026-11-06=0.21 --json
  "$V" drive --run-dir "$RUN_DIR" --label rec-01-abroad -- tx get --env test --id abroad --json
  jq -e '.data.transaction | .is_estimate and .subcat_amount_milli == 210000 and .orig_currency == "JPY" and .orig_amount_milli == 1000000' "$EVIDENCE_DIR/rec-01-abroad.json"
  ```

- **Record the schema before any `reconcile` command.** The dump holds every `sqlite_master` entry, every column, and `user_version`. The ledger has exactly the 11 original tables.

  ```bash
  cat > "$RUN_DIR/dump-schema.py" <<'PY'
  import contextlib
  import json
  import sqlite3
  import sys

  with contextlib.closing(sqlite3.connect(sys.argv[1])) as db:
      objects = db.execute("SELECT type, name, sql FROM sqlite_master ORDER BY type, name").fetchall()
      tables = [name for kind, name, _ in objects if kind == "table"]
      columns = {name: db.execute(f'PRAGMA table_info("{name}")').fetchall() for name in tables}
      user_version = db.execute("PRAGMA user_version").fetchone()[0]
  print(json.dumps({"user_version": user_version, "tables": tables, "columns": columns, "objects": objects}, ensure_ascii=False, indent=1))
  PY
  python3 -E "$RUN_DIR/dump-schema.py" "$KURAMAI_DATA_DIR/test.db" > "$RUN_DIR/baseline-schema.json"
  jq -e '.user_version == 1 and .tables == ["budgets", "categories", "ledger_cas_guard", "ledger_meta", "merchants", "payment_accounts", "recurring_rules", "subcategories", "tags", "transactions", "tx_tags"]' "$RUN_DIR/baseline-schema.json"
  ```

- **Save and list a statement profile.** The saved profile comes back from `profile list`.

  ```bash
  cat > "$RUN_DIR/profile.json" <<'JSON'
  {"id": "sample-pdf", "name": "範例銀行", "format": "pdf", "account_id": "bank", "date_format": "yyy/mm/dd",
   "columns": {"date": "交易日期", "description": "摘要", "debit": "支出金額", "credit": "存入金額", "balance": "餘額", "note": "附註"},
   "ending_balance_regex": "期末餘額：(?P<date>[\\d/]+) (?P<balance>[\\d,]+) 元"}
  JSON
  "$V" drive --run-dir "$RUN_DIR" --label rec-02-profile-set -- reconcile profile set --env test --input "$RUN_DIR/profile.json" --json
  "$V" drive --run-dir "$RUN_DIR" --label rec-02-profile-list -- reconcile profile list --env test --json
  jq -e '[.data.profiles[] | [.id, .format, .account_id]] == [["sample-pdf", "pdf", "bank"]]' "$EVIDENCE_DIR/rec-02-profile-list.json"
  ```

- **Test the profile without a session.** `profile test` reads 3 lines and the ending balance. It is a local preview, so it names the unmapped person.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label rec-02-profile-test --stdin-file "$RUN_DIR/pdf-password.txt" -- reconcile profile test --env test --profile sample-pdf --file "$PDF" --password-stdin --json
  jq -e '.data | .statement_summary.line_count == 3 and .statement_summary.outflow_milli == 895000 and .ending_date == "2026-11-30" and .ending_balance_milli == 9105000 and .unmapped_names == ["王○明"]' "$EVIDENCE_DIR/rec-02-profile-test.json"
  ```

- **Save and list the PDF password.** The list says `usable: true` and never prints the password.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label rec-03-password-set --stdin-file "$RUN_DIR/pdf-password.txt" -- reconcile password set --env test --profile sample-pdf --account bank --password-stdin --json
  "$V" drive --run-dir "$RUN_DIR" --label rec-03-password-list -- reconcile password list --env test --json
  jq -e '.data.passwords == [{profile_id: "sample-pdf", account_id: "bank", usable: true}]' "$EVIDENCE_DIR/rec-03-password-list.json"
  expect_exit 1 grep -l '範例密碼' "$EVIDENCE_DIR"/rec-03-*.txt
  ```

- **Fail without a password or with a wrong one.** Both exit `1`, with `PDF_PASSWORD_REQUIRED` and `PDF_WRONG_PASSWORD`.

  ```bash
  echo wrong > "$RUN_DIR/wrong-password.txt"
  expect_exit 1 "$V" drive --run-dir "$RUN_DIR" --label rec-04-no-password -- reconcile start --env test --account bank --file "$PDF" --format pdf --profile sample-pdf --json
  expect_exit 1 "$V" drive --run-dir "$RUN_DIR" --label rec-04-wrong-password --stdin-file "$RUN_DIR/wrong-password.txt" -- reconcile start --env test --account bank --file "$PDF" --profile sample-pdf --password-stdin --json
  jq -e '.error.code == "PDF_PASSWORD_REQUIRED"' "$EVIDENCE_DIR/rec-04-no-password.json"
  jq -e '.error.code == "PDF_WRONG_PASSWORD"' "$EVIDENCE_DIR/rec-04-wrong-password.json"
  ```

- **Block an unmapped person by default.** JSON and text mode both exit `2` and report a count of 1. Only JSON carries the code `UNMAPPED_COUNTERPARTY`. Neither the output nor any local file contains the name.

  ```bash
  expect_exit 2 "$V" drive --run-dir "$RUN_DIR" --label rec-05-blocked -- reconcile start --env test --account bank --file "$PDF" --profile sample-pdf --use-saved-password --json
  expect_exit 2 "$V" drive --run-dir "$RUN_DIR" --label rec-05-blocked-text -- reconcile start --env test --account bank --file "$PDF" --profile sample-pdf --use-saved-password
  jq -e '.error.code == "UNMAPPED_COUNTERPARTY" and .error.details == {unmapped_count: 1}' "$EVIDENCE_DIR/rec-05-blocked.json"
  grep -qx 'exit_code=2' "$EVIDENCE_DIR/rec-05-blocked-text.txt"
  grep -qF '（1 個）' "$EVIDENCE_DIR/rec-05-blocked-text.txt"
  expect_exit 1 grep -l '王○明' "$EVIDENCE_DIR"/rec-05-*.txt
  expect_exit 1 grep -rl '王○明' "$KURAMAI_DATA_DIR"
  ```

- **Reveal the names only on request.** `--show-unmapped` still exits `2`, and only `details.unmapped_names` carries the name.

  ```bash
  expect_exit 2 "$V" drive --run-dir "$RUN_DIR" --label rec-06-show-unmapped -- reconcile start --env test --account bank --file "$PDF" --profile sample-pdf --use-saved-password --show-unmapped --json
  jq -e '.error | .details == {unmapped_count: 1, unmapped_names: ["王○明"]} and (.message | contains("王○明") | not)' "$EVIDENCE_DIR/rec-06-show-unmapped.json"
  ```

- **Map the person to a nickname.** One rule covers the masked and the full name. `self_names` is a separate request that maps the user's own name to `本人`. `nickname test` returns the replaced text.

  ```bash
  echo '{"id": "roommate", "nickname": "室友", "patterns": ["王○明", "王小明"]}' > "$RUN_DIR/nickname.json"
  echo '{"self_names": ["林範例"]}' > "$RUN_DIR/self-names.json"
  echo '{"text": "林範例 轉帳 王小明"}' > "$RUN_DIR/nickname-text.json"
  "$V" drive --run-dir "$RUN_DIR" --label rec-07-nickname-set --stdin-file "$RUN_DIR/nickname.json" -- reconcile nickname set --env test --input - --json
  "$V" drive --run-dir "$RUN_DIR" --label rec-07-self-set -- reconcile nickname set --env test --input "$RUN_DIR/self-names.json" --json
  "$V" drive --run-dir "$RUN_DIR" --label rec-07-nickname-list -- reconcile nickname list --env test --json
  "$V" drive --run-dir "$RUN_DIR" --label rec-07-nickname-test -- reconcile nickname test --env test --input "$RUN_DIR/nickname-text.json" --json
  jq -e '.data == {self_names: ["林範例"], nicknames: [{id: "roommate", nickname: "室友", patterns: ["王○明", "王小明"]}]}' "$EVIDENCE_DIR/rec-07-nickname-list.json"
  jq -e '.data == {sanitized_text: "本人 轉帳 室友", unmapped_names: []}' "$EVIDENCE_DIR/rec-07-nickname-test.json"
  ```

- **Start and show the session.** 3 lines are read, `line-001` matches `market` automatically, and 2 lines are pending. `show` returns the same revision, and a second `start` exits `1` with `SESSION_EXISTS`.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label rec-08-start -- reconcile start --env test --account bank --file "$PDF" --profile sample-pdf --use-saved-password --json
  "$V" drive --run-dir "$RUN_DIR" --label rec-08-show -- reconcile show --env test --account bank --json
  expect_exit 1 "$V" drive --run-dir "$RUN_DIR" --label rec-08-exists -- reconcile start --env test --account bank --file "$PDF" --profile sample-pdf --use-saved-password --json
  jq -e '.data | .counts == {total: 3, matched_auto: 1, pending: 2, resolved: 0, ignored: 0, invalidated: 0, already_committed: 0} and .items[0].resolution == {action: "match", tx_id: "market"} and .items[1].candidate_tx_ids == ["abroad"] and .items[2].line.counterparty_nickname == "室友"' "$EVIDENCE_DIR/rec-08-start.json"
  jq -se '.[0].data == .[1].data' "$EVIDENCE_DIR/rec-08-start.json" "$EVIDENCE_DIR/rec-08-show.json"
  jq -e '.error.code == "SESSION_EXISTS"' "$EVIDENCE_DIR/rec-08-exists.json"
  ```

- **Abort and start again.** After `abort`, `show` exits `1` with `NOT_FOUND` and the ledger version is unchanged. The new session reads the password from stdin.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label rec-09-abort -- reconcile abort --env test --account bank --json
  expect_exit 1 "$V" drive --run-dir "$RUN_DIR" --label rec-09-show -- reconcile show --env test --account bank --json
  "$V" drive --run-dir "$RUN_DIR" --label rec-09-restart --stdin-file "$RUN_DIR/pdf-password.txt" -- reconcile start --env test --account bank --file "$PDF" --format pdf --profile sample-pdf --password-stdin --json
  jq -e '.data.account_id == "bank"' "$EVIDENCE_DIR/rec-09-abort.json"
  jq -e '.error.code == "NOT_FOUND"' "$EVIDENCE_DIR/rec-09-show.json"
  jq -se '.[0].data.ledger_version == .[1].data.ledger_version and .[0].data.session_id != .[1].data.session_id' "$EVIDENCE_DIR/rec-08-start.json" "$EVIDENCE_DIR/rec-09-restart.json"
  ```

- **Settle the estimate and ignore the transfer.** Every resolve request repeats the current `session_id` and `revision_id`, and the response carries the next `revision_id`.

  ```bash
  jq '.data | {session_id, revision_id, resolutions: [{item_id: "line-002", action: "settle_fx", tx_id: "abroad"}, {item_id: "line-003", action: "ignore"}]}' "$EVIDENCE_DIR/rec-09-restart.json" > "$RUN_DIR/resolve-1.json"
  "$V" drive --run-dir "$RUN_DIR" --label rec-10-resolve --stdin-file "$RUN_DIR/resolve-1.json" -- reconcile resolve --env test --account bank --input - --json
  jq -e '.data.counts | .pending == 0 and .resolved == 1 and .ignored == 1' "$EVIDENCE_DIR/rec-10-resolve.json"
  ```

- **Block a balance mismatch.** Ignoring the 500 transfer leaves the book balance at 9,605. `commit` exits `1` with `BALANCE_MISMATCH`, and `abroad` is still an estimate.

  ```bash
  expect_exit 1 "$V" drive --run-dir "$RUN_DIR" --label rec-11-mismatch -- reconcile commit --env test --account bank --json
  jq -e '.error.code == "BALANCE_MISMATCH" and .error.details.balance_mismatch == {ending_date: "2026-11-30", expected_milli: 9105000, computed_milli: 9605000, delta_milli: -500000}' "$EVIDENCE_DIR/rec-11-mismatch.json"
  "$V" drive --run-dir "$RUN_DIR" --label rec-11-abroad -- tx get --env test --id abroad --json
  jq -e '.data.transaction.is_estimate' "$EVIDENCE_DIR/rec-11-abroad.json"
  ```

- **Fix the mismatch with a backfill.** A new decision replaces the `ignore`. The note contains the real name on purpose, and the saved decision already shows the nickname.

  ```bash
  jq '.data | {session_id, revision_id, resolutions: [{item_id: "line-003", action: "backfill", new_tx: {kind: "expense", item: "聚餐", note: "和王小明吃飯", subcategory_id: "dinner", payment_method: "remit"}}]}' "$EVIDENCE_DIR/rec-10-resolve.json" > "$RUN_DIR/resolve-2.json"
  "$V" drive --run-dir "$RUN_DIR" --label rec-12-backfill -- reconcile resolve --env test --account bank --input "$RUN_DIR/resolve-2.json" --json
  jq -e '.data | .counts.resolved == 2 and .counts.ignored == 0 and .items[2].resolution.action == "backfill" and .items[2].resolution.new_tx.note == "和室友吃飯"' "$EVIDENCE_DIR/rec-12-backfill.json"
  ```

- **Change the ledger, then refresh.** The December transactions raise `ledger_version`. `commit` exits `1` with `VERSION_CONFLICT`. `refresh` adopts the new version and keeps both decisions.

  ```bash
  cat > "$RUN_DIR/december.json" <<'JSON'
  {"operations": [
    {"op": "tx_add", "input": {"id": "twin-a", "kind": "expense", "date": "2026-12-02", "item": "咖啡", "subcategory_id": "lunch", "account_id": "bank", "payment_method": "card", "amount_milli": 60000}},
    {"op": "tx_add", "input": {"id": "twin-b", "kind": "expense", "date": "2026-12-02", "item": "咖啡", "subcategory_id": "lunch", "account_id": "bank", "payment_method": "card", "amount_milli": 60000}},
    {"op": "tx_add", "input": {"id": "typo", "kind": "expense", "date": "2026-12-03", "item": "晚餐", "subcategory_id": "dinner", "account_id": "bank", "payment_method": "card", "amount_milli": 90000}}
  ]}
  JSON
  "$V" drive --run-dir "$RUN_DIR" --label rec-13-concurrent -- batch apply --env test --input "$RUN_DIR/december.json" --json
  expect_exit 1 "$V" drive --run-dir "$RUN_DIR" --label rec-13-conflict -- reconcile commit --env test --account bank --json
  "$V" drive --run-dir "$RUN_DIR" --label rec-13-refresh -- reconcile refresh --env test --account bank --json
  jq -e '.error.code == "VERSION_CONFLICT" and (.error.message | contains("kuramai reconcile refresh --env test --account bank"))' "$EVIDENCE_DIR/rec-13-conflict.json"
  jq -se '.[1].data.ledger_version == .[0].data.ledger_version and .[1].data.counts.resolved == 2 and .[1].data.counts.invalidated == 0' "$EVIDENCE_DIR/rec-13-concurrent.json" "$EVIDENCE_DIR/rec-13-refresh.json"
  ```

- **Commit and upload once.** Exit code is `0`, the session closes, `ledger_version` rises by 1, and snapshot sequence 1 is uploaded.

  ```bash
  SESSION_ID=$(jq -r '.data.session_id' "$EVIDENCE_DIR/rec-13-refresh.json")
  REVISION_ID=$(jq -r '.data.revision_id' "$EVIDENCE_DIR/rec-13-refresh.json")
  "$V" drive --run-dir "$RUN_DIR" --label rec-14-commit -- reconcile commit --env test --account bank --expected-session "$SESSION_ID" --expected-revision "$REVISION_ID" --sync --json
  jq -se '.[1].data.ledger_version == .[0].data.ledger_version + 1 and .[1].data.session_closed and .[1].data.balance_mismatch == null and (.[1].data.changed_transaction_ids | length) == 2 and .[1].sync.uploaded and .[1].sync.seq == 1' "$EVIDENCE_DIR/rec-13-refresh.json" "$EVIDENCE_DIR/rec-14-commit.json"
  ```

- **Confirm the settled transaction.** `is_estimate` is now `false`, the amount is the statement's 215, and the original currency and amount are unchanged.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label rec-15-abroad -- tx get --env test --id abroad --json
  jq -e '.data.transaction | (.is_estimate | not) and .subcat_amount_milli == 215000 and .account_delta_milli == -215000 and .orig_currency == "JPY" and .orig_amount_milli == 1000000' "$EVIDENCE_DIR/rec-15-abroad.json"
  ```

- **Decrypt the R2 snapshot and check privacy.** The helper opens the real `.enc` object with the recovery key. The `.db` has the same schema dump as before any `reconcile` command, no real or masked name in its raw bytes, the nickname in the note, and the settled JPY row with `is_estimate` 0.

  ```bash
  cat > "$RUN_DIR/open-snapshot.go" <<'GO'
  package main

  import (
      "io"
      "os"

      kuramaisync "github.com/JayWu07291/kuramai/sync"
  )

  func must[T any](v T, err error) T {
      if err != nil {
          panic(err)
      }
      return v
  }

  func main() {
      keyID, key, err := kuramaisync.DecodeRecoveryKey(string(must(io.ReadAll(os.Stdin))))
      must(keyID, err)
      raw, _, err := kuramaisync.OpenSnapshot(must(os.ReadFile(os.Args[1])), map[string][]byte{keyID: key})
      must(raw, err)
      must(0, os.WriteFile(os.Args[2], raw, 0o600))
  }
  GO
  cat > "$RUN_DIR/check-snapshot.py" <<'PY'
  import contextlib
  import pathlib
  import sqlite3
  import sys

  path = sys.argv[1]
  raw = pathlib.Path(path).read_bytes()
  for name in ("王○明", "王小明", "林範例"):
      if name.encode() in raw:
          raise SystemExit(f"the snapshot contains {name}")
  with contextlib.closing(sqlite3.connect(path)) as db:
      notes = db.execute("SELECT note FROM transactions WHERE item = '聚餐'").fetchall()
      settled = db.execute(
          "SELECT is_estimate, pending_fill, orig_currency, orig_amount, account_delta, subcat_amount FROM transactions WHERE id = 'abroad'"
      ).fetchall()
  if notes != [("和室友吃飯",)]:
      raise SystemExit(f"unexpected backfill note: {notes}")
  if settled != [(0, 0, "JPY", 1000000, -215000, 215000)]:
      raise SystemExit(f"unexpected settled row: {settled}")
  print("SNAPSHOT_PRIVACY_OK")
  PY
  ENC=$(find "$RUN_DIR/r2-objects/snapshots" -name '*.enc')
  jq -r '.data.recovery_key' "$EVIDENCE_DIR/rec-01-init.json" | go run "$RUN_DIR/open-snapshot.go" "$ENC" "$RUN_DIR/snapshot.db"
  python3 -E "$RUN_DIR/dump-schema.py" "$RUN_DIR/snapshot.db" > "$RUN_DIR/snapshot-schema.json"
  diff "$RUN_DIR/baseline-schema.json" "$RUN_DIR/snapshot-schema.json"
  python3 -E "$RUN_DIR/check-snapshot.py" "$RUN_DIR/snapshot.db" | tee "$EVIDENCE_DIR/rec-16-snapshot-privacy.txt"
  ```

- **Check the local files.** Only the nickname file holds the real names. The ledger and the saved history do not. The assignment also fails when `grep` reports a read error.

  ```bash
  NAMED_FILES=$(grep -rlE '王○明|王小明|林範例' "$KURAMAI_DATA_DIR")
  test "$NAMED_FILES" = "$KURAMAI_DATA_DIR/reconcile/test/nicknames.json"
  ```

- **Import the same period again.** All 3 lines are reported as `already_committed`. Committing the empty session changes no transaction and keeps the version.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label rec-17-again -- reconcile start --env test --account bank --file "$PDF" --profile sample-pdf --use-saved-password --json
  "$V" drive --run-dir "$RUN_DIR" --label rec-17-commit -- reconcile commit --env test --account bank --json
  jq -e '.data.counts | .total == 0 and .already_committed == 3' "$EVIDENCE_DIR/rec-17-again.json"
  jq -se '.[1].data.ledger_version == .[0].data.ledger_version and .[1].data.changed_transaction_ids == []' "$EVIDENCE_DIR/rec-14-commit.json" "$EVIDENCE_DIR/rec-17-commit.json"
  ```

- **Match, adjust, and override the balance.** A standard JSON statement needs no profile. `line-001` has 2 equal candidates, so it stays pending until `match`. `line-002` corrects `typo` from 90 to 95. `line-003` is ignored, so the balance is off by 9 and the commit needs `--allow-balance-mismatch`.

  ```bash
  cat > "$RUN_DIR/statement.json" <<'JSON'
  {"schema_version": 1, "account_id": "bank", "ending_date": "2026-12-31", "ending_balance_milli": 8881000, "lines": [
    {"date": "2026-12-02", "description": "咖啡", "amount_milli": -60000},
    {"date": "2026-12-03", "description": "晚餐", "amount_milli": -95000},
    {"date": "2026-12-04", "description": "手續費", "amount_milli": -9000}
  ]}
  JSON
  "$V" drive --run-dir "$RUN_DIR" --label rec-18-start -- reconcile start --env test --account bank --file "$RUN_DIR/statement.json" --format json --json
  jq -e '.data | .counts.pending == 3 and (.items[0].exact_tx_ids | sort) == ["twin-a", "twin-b"]' "$EVIDENCE_DIR/rec-18-start.json"
  jq '.data | {session_id, revision_id, resolutions: [{item_id: "line-001", action: "match", tx_id: "twin-a"}, {item_id: "line-002", action: "adjust_amount", tx_id: "typo"}, {item_id: "line-003", action: "ignore"}]}' "$EVIDENCE_DIR/rec-18-start.json" > "$RUN_DIR/resolve-3.json"
  "$V" drive --run-dir "$RUN_DIR" --label rec-18-resolve -- reconcile resolve --env test --account bank --input "$RUN_DIR/resolve-3.json" --json
  expect_exit 1 "$V" drive --run-dir "$RUN_DIR" --label rec-18-blocked -- reconcile commit --env test --account bank --json
  "$V" drive --run-dir "$RUN_DIR" --label rec-18-allowed -- reconcile commit --env test --account bank --allow-balance-mismatch --json
  "$V" drive --run-dir "$RUN_DIR" --label rec-18-typo -- tx get --env test --id typo --json
  jq -e '.error.code == "BALANCE_MISMATCH"' "$EVIDENCE_DIR/rec-18-blocked.json"
  jq -e '.data | .session_closed and .balance_mismatch.delta_milli == -9000 and .changed_transaction_ids == ["typo"]' "$EVIDENCE_DIR/rec-18-allowed.json"
  jq -e '.data.transaction.subcat_amount_milli == 95000' "$EVIDENCE_DIR/rec-18-typo.json"
  ```

- **Delete the local settings.** Each command exits `0`, and the lists are empty afterward. `nickname delete` does not touch `self_names`, so an empty list clears them.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label rec-19-password-delete -- reconcile password delete --env test --profile sample-pdf --json
  "$V" drive --run-dir "$RUN_DIR" --label rec-19-profile-delete -- reconcile profile delete --env test --id sample-pdf --json
  "$V" drive --run-dir "$RUN_DIR" --label rec-19-nickname-delete -- reconcile nickname delete --env test --id roommate --json
  echo '{"self_names": []}' > "$RUN_DIR/no-self-names.json"
  "$V" drive --run-dir "$RUN_DIR" --label rec-19-self-clear -- reconcile nickname set --env test --input "$RUN_DIR/no-self-names.json" --json
  "$V" drive --run-dir "$RUN_DIR" --label rec-19-passwords -- reconcile password list --env test --json
  "$V" drive --run-dir "$RUN_DIR" --label rec-19-profiles -- reconcile profile list --env test --json
  "$V" drive --run-dir "$RUN_DIR" --label rec-19-nicknames -- reconcile nickname list --env test --json
  jq -se '.[0].data.passwords == [] and .[1].data.profiles == [] and .[2].data.self_names == [] and .[2].data.nicknames == []' "$EVIDENCE_DIR/rec-19-passwords.json" "$EVIDENCE_DIR/rec-19-profiles.json" "$EVIDENCE_DIR/rec-19-nicknames.json"
  ```

## Gotchas

- `profile test`, `nickname list`, and `nickname test` print real names by design. Never use a real statement or a real name in a verification run, because transcripts keep them.
- Pass secrets only through `--stdin-file`. `--password-stdin=<value>` is rejected, and `drive` records every argument in the transcript.
- `--password-stdin` and `--use-saved-password` are mutually exclusive, and both apply only to PDF statements.
- Without `--profile`, only the standard JSON statement format works. CSV and PDF exit `2`.
- If `resolve` fails before its first save, nothing is saved. An old `revision_id` exits `1` with `SESSION_CONFLICT`, an unknown `item_id` exits `1` with `NOT_FOUND`, and a malformed or invalid decision exits `2`. Read `show` again and rebuild the request.
- If a later decision fails while `resolve` is saving, the earlier ones stay saved and the result is `partial` (exit `5`). Do not resend the whole request. Send the remaining decisions with the returned `revision_id`.
- `settle_fx` and `adjust_amount` need a `tx_id`. An estimate cannot use `match`.
- `backfill` with `use_original_currency` may look up a market rate. Pass `--rate` to `commit` to keep the run offline.
- `commit` with an undecided line exits `1` with `PENDING_ITEMS` before the balance is checked.
- `profile delete` also deletes the password saved for that profile.
- Linux without the overlay returns `DPAPI_UNSUPPORTED` for `reconcile password`. `profile test --password-stdin` works there, because it reads only local reconcile files. `start --password-stdin` still needs the overlay, because it opens the ledger and the credential store.
