# Import historical transactions

Import lets a user validate and atomically import historical bookkeeping records into an empty ledger from either a Simple Accounting CSV (`import simple-accounting`) or a pre-processed rich JSON file (`import prepared`), creating a local `.bak` backup and an archived zero-balance「簡單記帳」account.

## Sub-features

- `import-simple-preview` validates CSV columns, amounts, dates, and category mappings without modifying the ledger.
- `import-simple-commit` atomically imports mapped CSV rows, writes a `.bak` backup, and leaves「簡單記帳」archived with zero balance.
- `import-prepared-preview` validates a prepared JSON file (including custom subcategories, merchants, tags, and transactions) offline without modifying the ledger.
- `import-prepared-commit` atomically creates declared settings and transactions in the archived「簡單記帳」account.
- `import-nonempty-refusal` refuses a second import once the ledger already has live non-opening transactions.

## How to get to it (user POV)

- Run `kuramai import simple-accounting --env test --file <csv> --map <json> --preview [--json]`.
- Run `kuramai import simple-accounting --env test --file <csv> --map <json> [--sync] [--json]`.
- Run `kuramai import prepared --env test --file <json> --preview [--json]`.
- Run `kuramai import prepared --env test --file <json> [--sync] [--json]`.

## Driving it with verify-kuramai.sh

Preconditions:

- Launched WITHOUT `--seed`, so the ledger has no live transaction. The shell is prepared as in [Driving conventions](./README.md#driving-conventions).
- `doctor` reports `DOCTOR_OK`, `PROTOCOL_VERSION=2`, and `LEDGER_VERSION=0`.
- The fixture files exist inside `$RUN_DIR`. `lunch` and `salary` are default subcategory IDs.

  ```bash
  cat > "$RUN_DIR/simple.csv" <<'CSV'
  日期,時間,類型,大分類,小分類,細分類,金額,備註
  2026-10-01,12:00,支出,飲食,午餐,,180,小籠包
  2026-10-02,09:00,收入,薪水,正職,,50000,十月薪水
  CSV
  echo '{"mappings": [{"kind": "expense", "major": "飲食", "minor": "午餐", "detail": "", "subcategory_id": "lunch"}, {"kind": "income", "major": "薪水", "minor": "正職", "detail": "", "subcategory_id": "salary"}]}' > "$RUN_DIR/map.json"
  cat > "$RUN_DIR/prepared.json" <<'JSON'
  {"version": 1,
   "subcategories": [{"id": "resale", "category_id": "trade", "kind": "income", "name": "二手代購", "icon": "hand-coins", "swatch": 7}],
   "merchants": [{"id": "verify-shop", "name": "驗證店家"}],
   "tags": [{"id": "verify-tag", "name": "驗證標籤"}],
   "transactions": [
     {"date": "2026-10-01", "kind": "expense", "subcategory_id": "lunch", "amount": 120.5, "item": "便當", "merchant_id": "verify-shop", "tag_ids": ["verify-tag"], "note": "匯入備註"},
     {"date": "2026-10-02", "kind": "income", "subcategory_id": "resale", "amount": 500, "item": "舊鍵盤"}
   ]}
  JSON
  ```

- **Preview the prepared JSON.** Exit code is `0`. The result counts 2 transactions and 1 declared item of each setting, and the totals match the file.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label import-01-preview -- import prepared --env test --file "$RUN_DIR/prepared.json" --preview --json
  jq -e '.protocol_version == 2 and (.data | .transaction_count == 2 and .expense_total_milli == 120500 and .income_total_milli == 500000 and .opening_balance_milli == -379500 and .subcategory_count == 1 and .merchant_count == 1 and .tag_count == 1)' "$EVIDENCE_DIR/import-01-preview.json"
  ```

- **Confirm that the preview wrote nothing.** `ledger_version` is still 0, and no `.bak` file exists.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label import-02-status -- status --env test --json
  jq -e '.data.ledger_version == 0' "$EVIDENCE_DIR/import-02-status.json"
  matches=$(find "$KURAMAI_DATA_DIR" -name '*.bak')
  test -z "$matches"
  ```

- **Commit the prepared import.** Exit code is `0`, and the result has a non-empty backup file, a new `ledger_version`, and the added setting counts.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label import-03-commit -- import prepared --env test --file "$RUN_DIR/prepared.json" --json
  jq -e '.sync == null and (.data | .ledger_version > 0 and .transaction_count == 2 and .added_subcategory_count == 1 and .added_merchant_count == 1 and .added_tag_count == 1)' "$EVIDENCE_DIR/import-03-commit.json"
  test -s "$(jq -r '.data.backup_path' "$EVIDENCE_DIR/import-03-commit.json")"
  ```

- **Read the import back.** Both transactions are on account `簡單記帳`, and only `便當` has a merchant, a tag, and a note. The declared subcategory exists, and the account is archived with balance 0.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label import-04-list -- tx list --env test --json
  "$V" drive --run-dir "$RUN_DIR" --label import-04-categories -- category list --env test --json
  "$V" drive --run-dir "$RUN_DIR" --label import-04-accounts -- account list --env test --json
  jq -e '.data.transactions | length == 2 and all(.[]; .account.name == "簡單記帳") and (.[] | select(.item == "便當") | .merchant.name == "驗證店家" and [.tags[].name] == ["驗證標籤"] and .note == "匯入備註" and .subcat_amount_milli == 120500)' "$EVIDENCE_DIR/import-04-list.json"
  jq -e '.data.transactions[] | select(.item == "舊鍵盤") | .merchant == null and .tags == [] and .note == null' "$EVIDENCE_DIR/import-04-list.json"
  jq -e 'any(.data.categories[].subcategories[]; .id == "resale")' "$EVIDENCE_DIR/import-04-categories.json"
  jq -e '[.data.archived[] | [.name, .balance_milli]] == [["簡單記帳", 0]]' "$EVIDENCE_DIR/import-04-accounts.json"
  ```

- **Refuse an import into a non-empty ledger.** Exit code is `1` with `INTERNAL_ERROR`, the message says that live transactions already exist, and `ledger_version` does not change.

  ```bash
  expect_exit 1 "$V" drive --run-dir "$RUN_DIR" --label import-05-refused -- import simple-accounting --env test --file "$RUN_DIR/simple.csv" --map "$RUN_DIR/map.json" --json
  "$V" drive --run-dir "$RUN_DIR" --label import-05-status -- status --env test --json
  jq -e '.outcome == "error" and .error.code == "INTERNAL_ERROR" and (.error.message | contains("帳本已有存活非期初交易"))' "$EVIDENCE_DIR/import-05-refused.json"
  jq -se '.[0].data.ledger_version == .[1].data.ledger_version' "$EVIDENCE_DIR/import-03-commit.json" "$EVIDENCE_DIR/import-05-status.json"
  ```

- **Preview and commit the CSV in a fresh run.** The preview counts 2 rows with nothing unmapped, keeps version 0, and writes no `.bak` file. The commit writes a backup, and `tx list` shows both rows.

  ```bash
  "$V" launch --run-id "$RUN_ID-b"
  B_DIR="/tmp/kuramai-verify-$RUN_ID-b"
  B_EVIDENCE="/tmp/kuramai-verify-evidence-$RUN_ID-b"
  RUN_DIRS+=("$B_DIR")
  "$V" doctor --run-dir "$B_DIR"
  "$V" drive --run-dir "$B_DIR" --label import-06-preview -- import simple-accounting --env test --file "$RUN_DIR/simple.csv" --map "$RUN_DIR/map.json" --preview --json
  "$V" drive --run-dir "$B_DIR" --label import-06-status -- status --env test --json
  matches=$(find "$B_DIR/appdata/kuramai" -name '*.bak')
  test -z "$matches"
  "$V" drive --run-dir "$B_DIR" --label import-06-commit -- import simple-accounting --env test --file "$RUN_DIR/simple.csv" --map "$RUN_DIR/map.json" --json
  "$V" drive --run-dir "$B_DIR" --label import-06-list -- tx list --env test --json
  jq -e '.data | .count == 2 and .expense_total_milli == 180000 and .income_total_milli == 50000000 and .unmapped == [] and .multi_mapped == []' "$B_EVIDENCE/import-06-preview.json"
  jq -e '.data.ledger_version == 0' "$B_EVIDENCE/import-06-status.json"
  test -s "$(jq -r '.data.backup_path' "$B_EVIDENCE/import-06-commit.json")"
  jq -e '[.data.transactions[] | [.date, .subcategory.id, .subcat_amount_milli]] | sort == [["2026-10-01", "lunch", 180000], ["2026-10-02", "salary", 50000000]]' "$B_EVIDENCE/import-06-list.json"
  ```

## Gotchas

- Both import commands reject any ledger that already contains live non-opening transactions. Never prove commit behavior on a `--seed` run.
- This refusal has no dedicated error code. It reports `INTERNAL_ERROR`, so check the code, the message, and the unchanged version together.
- `--preview` and `--sync` are mutually exclusive and fail with exit `2` (`USAGE_ERROR`).
- `import prepared --preview` validates against the default settings, not the categories already saved in `test.db`. The real import validates again against the actual ledger settings.
- In `import simple-accounting`, unmapped or multi-mapped `(kind, major, minor, detail)` tuples succeed in `--preview` (listed in `data.unmapped` and `data.multi_mapped`) but fail with exit `2` on the actual commit.
- `import prepared` decodes JSON strictly. An extra key in the top-level object or in a transaction fails with exit `2`.
- `amount` in the prepared JSON and the CSV is in TWD with decimals, not in thousandths. Only the amount fields of the result are `_milli` integers in thousandths. Counts and `ledger_version` are plain integers.
