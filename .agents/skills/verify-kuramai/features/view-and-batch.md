# Composite views and atomic batch writes

Composite views let a client open one screen with one `kuramai` call, so every number on that screen comes from the same `ledger_version`. Batch apply lets a client submit many write operations that either all commit as one new `ledger_version` or leave the ledger untouched.

## Sub-features

- `view-home` returns one month of income, expense, daily transactions, budget status, and the recording streak.
- `view-overview` returns settings, usage counts, the home month, account balances, streak, budget, and sync status for app start.
- `view-calendar` returns the net amount of each day in a month.
- `view-stats` returns totals, category and merchant breakdowns, the previous period, and budget data for the `expense`, `income`, or `balance` tab.
- `view-stats-drill` lists the transactions behind one statistic.
- `view-prefill` returns settings, usage counts, and when `--subcategory` is supplied, frequent items and the last used payment for the entry screen.
- `view-consistency` proves that all 6 views agree on the same `ledger_version` and the same totals.
- `batch-commit` applies several operations as 1 `ledger_version` increment.
- `batch-rollback` writes nothing when any operation fails.
- `batch-version-conflict` rejects a stale `--expected-version` with `VERSION_CONFLICT`.

## How to get to it (user POV)

- Run `kuramai view home --env test --month YYYY-MM [--today YYYY-MM-DD] [--sync] [--json]`.
- Run `kuramai view overview --env test --month YYYY-MM [--today YYYY-MM-DD] [--sync] [--json]`.
- Run `kuramai view calendar --env test --month YYYY-MM [--sync] [--json]`.
- Run `kuramai view stats --env test --tab expense|income|balance --period month|six_month|year|custom [--anchor YYYY-MM|YYYY | --start YYYY-MM-DD --end YYYY-MM-DD] [--budget-month YYYY-MM] [--today YYYY-MM-DD] [--sync] [--json]`.
- Run `kuramai view stats-drill --env test --tab <tab> --period <period> [--anchor ... | --start ... --end ...] [--category <id>] [--subcategory <id>] [--merchant <id>] [--bucket YYYY-MM|YYYY-MM-DD] [--sync] [--json]`.
- Run `kuramai view prefill --env test [--subcategory <id>] [--sync] [--json]`.
- Run `kuramai batch apply --env test --input <path|-> [--expected-version N] [--offline] [--rate <currency>:<YYYY-MM-DD>=<rate>] [--sync] [--json]`.

## Driving it with verify-kuramai.sh

Preconditions:

- Launched with `--seed --today 2026-11-12`, and the shell prepared as in [Driving conventions](./README.md#driving-conventions).
- `doctor` reports `DOCTOR_OK`, `PROTOCOL_VERSION=2`, and `LEDGER_VERSION` > 0.

- **Record the baseline version.** `BASE_VER` is the version that every view must report.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label view-01-status -- status --env test --json
  BASE_VER=$(jq -r '.data.ledger_version' "$EVIDENCE_DIR/view-01-status.json")
  ```

- **Open all 6 views.** Each call exits `0`.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label view-02-home -- view home --env test --month 2026-11 --today 2026-11-12 --json
  "$V" drive --run-dir "$RUN_DIR" --label view-02-overview -- view overview --env test --month 2026-11 --today 2026-11-12 --json
  "$V" drive --run-dir "$RUN_DIR" --label view-02-calendar -- view calendar --env test --month 2026-11 --json
  "$V" drive --run-dir "$RUN_DIR" --label view-02-stats -- view stats --env test --tab expense --period month --anchor 2026-11 --today 2026-11-12 --json
  "$V" drive --run-dir "$RUN_DIR" --label view-02-stats-drill -- view stats-drill --env test --tab expense --period month --anchor 2026-11 --category food --json
  "$V" drive --run-dir "$RUN_DIR" --label view-02-prefill -- view prefill --env test --subcategory lunch --json
  jq -se --argjson v "$BASE_VER" 'length == 6 and all(.[]; .protocol_version == 2 and .outcome == "ok" and .data.ledger_version == $v)' "$EVIDENCE_DIR"/view-02-*.json
  ```

- **Check each view's content.** Home and overview carry the same month, streak, and budget. Overview also embeds the sync status, and prefill carries items and the last payments.

  ```bash
  jq -e '.data | .home.month == "2026-11" and (.home.days | length) > 0 and .streak.recorded_today and .budget.total_limit_milli > 0' "$EVIDENCE_DIR/view-02-home.json"
  jq -e --argjson v "$BASE_VER" '.data | (.settings.categories | length) > 0 and (.uses.subcategory_uses | length) > 0 and (.accounts.cash_and_bank | length) > 0 and .sync_status.ledger_version == $v and .sync_status.sync_status == "none"' "$EVIDENCE_DIR/view-02-overview.json"
  jq -e '.data | .query == {tab: "expense", period: "month", anchor: "2026-11"} and .has_previous and (.current.merchants | length) > 0' "$EVIDENCE_DIR/view-02-stats.json"
  jq -e '.data | .subcategory_id == "lunch" and (.item_usage | length) > 0 and .last_payments.expense.account_id != null' "$EVIDENCE_DIR/view-02-prefill.json"
  ```

- **Cross-check totals between views.** The home month equals the overview month, the calendar net equals the home net, the expense total equals the statistics total, and the drill total equals the `food` category.

  ```bash
  jq -ne --slurpfile h "$EVIDENCE_DIR/view-02-home.json" --slurpfile o "$EVIDENCE_DIR/view-02-overview.json" --slurpfile c "$EVIDENCE_DIR/view-02-calendar.json" --slurpfile s "$EVIDENCE_DIR/view-02-stats.json" --slurpfile d "$EVIDENCE_DIR/view-02-stats-drill.json" '
    ($h[0].data.home == $o[0].data.home) and ($h[0].data.streak == $o[0].data.streak) and ($h[0].data.budget == $o[0].data.budget)
    and ($c[0].data.net_milli == $h[0].data.home.net_milli)
    and ($s[0].data.current.total_milli == $h[0].data.home.expense_milli)
    and ($d[0].data.total_milli == ($s[0].data.current.categories[] | select(.category_id == "food").amount_milli))
    and ($d[0].data.count == ($d[0].data.transactions | length))'
  ```

- **Read the balance tab and a custom period.** `--bucket` narrows the balance drill to one point of the balance line.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label view-03-balance -- view stats --env test --tab balance --period year --anchor 2026 --today 2026-11-12 --json
  "$V" drive --run-dir "$RUN_DIR" --label view-03-bucket -- view stats-drill --env test --tab balance --period year --anchor 2026 --bucket 2026-11 --json
  "$V" drive --run-dir "$RUN_DIR" --label view-03-custom -- view stats --env test --tab income --period custom --start 2026-10-01 --end 2026-11-12 --today 2026-11-12 --json
  jq -ne --slurpfile b "$EVIDENCE_DIR/view-03-balance.json" --slurpfile d "$EVIDENCE_DIR/view-03-bucket.json" '($b[0].data.current.balance_line[] | select(.bucket == "2026-11").net_milli) == $d[0].data.total_milli'
  jq -e '.data | .query.start_date == "2026-10-01" and .query.end_date == "2026-11-12" and .current.total_milli > 0' "$EVIDENCE_DIR/view-03-custom.json"
  ```

- **Commit several operations at once.** The batch adds a tag, a merchant, and a transaction that uses both. Exit code is `0`, `applied_count` is 3, and `ledger_version` rises by exactly 1.

  ```bash
  cat > "$RUN_DIR/batch.json" <<'JSON'
  {"operations": [
    {"op": "tag_add", "input": {"id": "verify-batch-tag", "name": "批次標籤"}},
    {"op": "merchant_add", "input": {"id": "verify-batch-shop", "name": "批次店家"}},
    {"op": "tx_add", "input": {"id": "verify-batch-tx", "kind": "expense", "date": "2026-11-12", "item": "批次午餐", "subcategory_id": "lunch", "account_id": "bank", "payment_method": "card", "amount_milli": 120000, "merchant_id": "verify-batch-shop", "tag_ids": ["verify-batch-tag"]}}
  ]}
  JSON
  "$V" drive --run-dir "$RUN_DIR" --label batch-01-commit --stdin-file "$RUN_DIR/batch.json" -- batch apply --env test --input - --expected-version "$BASE_VER" --json
  jq -e --argjson v "$BASE_VER" '.data | .ledger_version == $v + 1 and .applied_count == 3 and [.results[].op] == ["tag_add", "merchant_add", "tx_add"] and .changed_transaction_ids == ["verify-batch-tx"]' "$EVIDENCE_DIR/batch-01-commit.json"
  "$V" drive --run-dir "$RUN_DIR" --label batch-02-read-back -- tx get --env test --id verify-batch-tx --json
  jq -e '.data.transaction | .merchant.name == "批次店家" and [.tags[].name] == ["批次標籤"]' "$EVIDENCE_DIR/batch-02-read-back.json"
  ```

- **Roll back when one operation fails.** The second operation names an account that does not exist. Exit code is `2` with `INVALID_PAYMENT_ACCOUNT`, the message names operation 2, and neither the tag nor a new version exists afterward.

  ```bash
  cat > "$RUN_DIR/batch-bad.json" <<'JSON'
  {"operations": [
    {"op": "tag_add", "input": {"id": "verify-rollback", "name": "不該存在"}},
    {"op": "tx_add", "input": {"kind": "expense", "date": "2026-11-12", "item": "失敗", "subcategory_id": "lunch", "account_id": "nope", "payment_method": "card", "amount_milli": 1000}}
  ]}
  JSON
  expect_exit 2 "$V" drive --run-dir "$RUN_DIR" --label batch-03-rollback -- batch apply --env test --input "$RUN_DIR/batch-bad.json" --json
  jq -e '.outcome == "error" and .error.code == "INVALID_PAYMENT_ACCOUNT" and (.error.message | contains("第 2 筆操作（tx_add）"))' "$EVIDENCE_DIR/batch-03-rollback.json"
  "$V" drive --run-dir "$RUN_DIR" --label batch-04-tags -- tag list --env test --json
  jq -e --argjson v "$BASE_VER" '.data.ledger_version == $v + 1 and all(.data.tags[]; .id != "verify-rollback")' "$EVIDENCE_DIR/batch-04-tags.json"
  ```

- **Reject a stale version.** Reusing the old `$BASE_VER` exits `1` with `VERSION_CONFLICT`, and the version stays at `BASE_VER + 1`.

  ```bash
  echo '{"operations": [{"op": "tag_add", "input": {"id": "verify-stale", "name": "過期版本"}}]}' > "$RUN_DIR/batch-stale.json"
  expect_exit 1 "$V" drive --run-dir "$RUN_DIR" --label batch-05-stale -- batch apply --env test --input "$RUN_DIR/batch-stale.json" --expected-version "$BASE_VER" --json
  jq -e '.error.code == "VERSION_CONFLICT"' "$EVIDENCE_DIR/batch-05-stale.json"
  "$V" drive --run-dir "$RUN_DIR" --label batch-06-status -- status --env test --json
  jq -e --argjson v "$BASE_VER" '.data.ledger_version == $v + 1' "$EVIDENCE_DIR/batch-06-status.json"
  ```

## Gotchas

- Pass `--today 2026-11-12` to `view home`, `view overview`, and `view stats` on the seeded ledger. Without it, streak and daily available amounts follow the real date.
- `view calendar`, `view stats-drill`, and `view prefill` do not accept `--today`.
- `--period custom` requires `--start` and `--end` and rejects `--anchor`. The other periods require `--anchor` and reject `--start` and `--end`.
- `batch apply` takes its request only through `--input`. Operation names use underscores (`tx_add`, `cash_count_add`, `opening_balance_set`, `budget_clear`), not the CLI words.
- Omitting `--subcategory` on `view prefill` returns `item_usage: []` and `last_payments: null`. Passing an unknown `--subcategory` exits `1` with `NOT_FOUND`.
- One batch cannot change the same ID of the same resource type twice, put 2 budget operations in one batch, or collide on the same transaction ID across `tx_*`, `cash_count_*`, `opening_balance_set`, and `account_add`'s opening balance. That exits `2` with `USAGE_ERROR`. Different resource types may share an ID string, for example a `tag_add` and a `merchant_add`.
- Resending a `tx_add` or `cash_count_add` with an existing `id` and identical content reports `idempotent_replay: true`. If every operation in a batch is an idempotent replay, `applied_count` is `0`, `ledger_version` does not increment, and `--expected-version` is not checked. Settings operations have no such replay. Resending an add with an explicit `id` that exists exits `1` with `VERSION_CONFLICT`. Resending it without an `id` exits `2` with `DUPLICATE_NAME`. `recurring_add` has no unique name, so resending it without an `id` creates a second rule.
