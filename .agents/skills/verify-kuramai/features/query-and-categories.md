# Query the ledger and manage transactions and settings

Query and settings commands let a user inspect status, rule constants, transactions, accounts, and budgets, record and correct transactions, and maintain accounts, categories, subcategories, merchants, tags, budgets, recurring transactions, and exchange rates, with optional optimistic concurrency control.

## Sub-features

- `query-meta` returns currencies, icons, transaction kinds (`tx_kinds`), account kinds, payment methods, name limits, and system subcategories without `--env`.
- `query-status` reports environment, pairing state, `ledger_version`, `synced_seq`, `pending_changes`, and `sync_status`.
- `tx-read` lists with filters, searches text, and gets one transaction.
- `tx-write` adds, edits, and deletes expenses, incomes, transfers, exchanges, and investment sales, with a caller-supplied `id` that makes a retry safe.
- `tx-foreign` records a foreign-currency amount with a given rate, leaves it pending offline, or settles it with the actual TWD amount.
- `tx-cash-count` adds, edits, and deletes a cash count (`盤點`).
- `tx-opening-balance` sets an account's opening balance and opening date.
- `account-manage` lists, details, adds, edits, archives, and unarchives payment accounts, and reads a balance on a date.
- `category-manage` lists, adds, edits, archives, and unarchives main categories.
- `subcategory-manage` does the same for subcategories through flags or `--input` JSON.
- `merchant-tag-manage` lists, adds, and edits merchants and tags.
- `budget-manage` gets, sets, and clears the monthly budget.
- `recurring-manage` lists, adds, edits, stops, resumes, and generates recurring transactions.
- `rate-lookup` gets market rates and fills pending transactions.
- `write-expected-version` rejects a stale `--expected-version` with `VERSION_CONFLICT`.

## How to get to it (user POV)

- Run `kuramai meta [--json]` or `kuramai status --env test [--sync] [--json]`.
- Run `kuramai tx list --env test [--month YYYY-MM] [--from YYYY-MM-DD] [--to YYYY-MM-DD] [--kind <kind>] [--account <id>] [--category <id>] [--subcategory <id>] [--merchant <id>] [--tag <id>] [--pending-fill true|false] [--is-estimate true|false] [--include-opening] [--limit N] [--offset N] [--sync] [--json]`.
- Run `kuramai tx get --env test --id <id> [--sync] [--json]` or `kuramai tx search --env test --query <text> [--limit N] [--sync] [--json]`.
- Run `kuramai tx add --env test --input <path|->`, `tx edit --id <id> --input <path|->`, or `tx delete --id <id>`.
- Run `kuramai tx cash-count add --env test --account <id> --date <YYYY-MM-DD> --actual-amount-milli <N> [--id <id>]` (or `--input <path|->`), `tx cash-count edit --id <id> [--account <id>] [--date <YYYY-MM-DD>] [--actual-amount-milli <N>]` (or `--input <path|->`), or `tx cash-count delete --id <id>`.
- Run `kuramai tx opening-balance set --env test --account <id> --date <YYYY-MM-DD> --amount-milli <N>` (or `--input <path|->`).
- Run `kuramai account list|detail|balance|add|edit|archive|unarchive --env test ...` (`account balance` accepts `--mode count|cost [--exclude-tx <id>] [--sync] [--json]`; `add`/`edit` accept flags or `--input <path|->`).
- Run `kuramai category list|add|edit|archive|unarchive --env test ...` or `kuramai subcategory list|add|edit|archive|unarchive --env test ...` (`add`/`edit` accept flags or `--input <path|->`).
- Run `kuramai merchant list|add|edit --env test ...` or `kuramai tag list|add|edit --env test ...` (`add`/`edit` accept flags or `--input <path|->`).
- Run `kuramai budget get --env test --month YYYY-MM [--today YYYY-MM-DD] [--sync] [--json]`, `budget set --input <path|->`, or `budget clear`.
- Run `kuramai recurring list|add|edit|stop|resume --env test ...` (`recurring add` JSON supports optional `"backfill_past": true`) or `kuramai recurring generate --env test [--today YYYY-MM-DD] [--sync] [--json]`.
- Run `kuramai rate get --env test --currency <code> --date <YYYY-MM-DD> [--json]`, `rate get --env test --input <path|-> [--json]`, or `kuramai rate fill --env test [--sync] [--json]`.
- Add `[--expected-version N] [--sync] [--json]` to any write above, except `recurring generate` and `rate fill`, which take only the flags shown above. Transaction writes, `recurring add`, and `recurring resume` also take `[--offline] [--rate <currency>:<YYYY-MM-DD>=<rate>]`.

## Driving it with verify-kuramai.sh

Preconditions:

- Launched with `--seed --today 2026-11-12`, and the shell prepared as in [Driving conventions](./README.md#driving-conventions).
- `doctor` reports `DOCTOR_OK`, `PROTOCOL_VERSION=2`, `ENV=test`, and `LEDGER_VERSION` > 0.
- No record uses an ID that starts with `verify-`.

- **Read the rule constants and status.** `meta` needs no `--env`. `status` gives `BASE_VER`.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label query-01-meta -- meta --json
  "$V" drive --run-dir "$RUN_DIR" --label query-01-status -- status --env test --json
  BASE_VER=$(jq -r '.data.ledger_version' "$EVIDENCE_DIR/query-01-status.json")
  jq -e '.protocol_version == 2 and (.data | .home_currency == "TWD" and .amount_scale == 1000 and .swatch_count == 10 and ([.account_kinds[].code] == ["cash", "bank", "ic_card", "investment"]) and (.system_subcategories | length) == 3)' "$EVIDENCE_DIR/query-01-meta.json"
  jq -e '.protocol_version == 2 and (.data | .env == "test" and (.paired | not) and .ledger_version > 0 and .sync_status == "none")' "$EVIDENCE_DIR/query-01-status.json"
  ```

- **List with filters.** The month list returns 5 rows of 2026-11. The combined filter returns only estimates of account `bank` in the date range. `--offset 1` starts at the second row.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label query-02-month -- tx list --env test --month 2026-11 --limit 5 --json
  "$V" drive --run-dir "$RUN_DIR" --label query-02-filter -- tx list --env test --from 2026-10-01 --to 2026-11-12 --kind expense --account bank --is-estimate true --json
  "$V" drive --run-dir "$RUN_DIR" --label query-02-offset -- tx list --env test --month 2026-11 --limit 1 --offset 1 --json
  "$V" drive --run-dir "$RUN_DIR" --label query-02-text -- tx list --env test --month 2026-11 --limit 3
  jq -e '.data.transactions | length == 5 and all(.[]; .date | startswith("2026-11"))' "$EVIDENCE_DIR/query-02-month.json"
  jq -e '.data.transactions | length > 0 and all(.[]; .is_estimate and .kind == "expense" and .account.id == "bank" and .date >= "2026-10-01" and .date <= "2026-11-12")' "$EVIDENCE_DIR/query-02-filter.json"
  jq -se '.[0].data.transactions[1].id == .[1].data.transactions[0].id' "$EVIDENCE_DIR/query-02-month.json" "$EVIDENCE_DIR/query-02-offset.json"
  test "$(awk -F'\t' '$1 ~ /^2026-11-[0-9][0-9]$/ { n++ } END { print n + 0 }' "$EVIDENCE_DIR/query-02-text.txt")" -eq 3
  ```

- **Add, retry, search, edit, and delete a transaction.** Resending the same request reports `idempotent_replay: true` and keeps the version. The same `id` with other content exits `1` with `VERSION_CONFLICT`. After `delete`, `tx get` exits `1` with `NOT_FOUND`.

  ```bash
  echo '{"id": "verify-lunch", "kind": "expense", "date": "2026-11-12", "item": "驗證便當", "subcategory_id": "lunch", "account_id": "bank", "payment_method": "card", "amount_milli": 135000}' > "$RUN_DIR/tx.json"
  jq -c '.amount_milli = 150000' "$RUN_DIR/tx.json" > "$RUN_DIR/tx-other.json"
  "$V" drive --run-dir "$RUN_DIR" --label query-03-add --stdin-file "$RUN_DIR/tx.json" -- tx add --env test --input - --json
  "$V" drive --run-dir "$RUN_DIR" --label query-03-retry --stdin-file "$RUN_DIR/tx.json" -- tx add --env test --input - --json
  expect_exit 1 "$V" drive --run-dir "$RUN_DIR" --label query-03-clash -- tx add --env test --input "$RUN_DIR/tx-other.json" --json
  "$V" drive --run-dir "$RUN_DIR" --label query-03-edit -- tx edit --env test --id verify-lunch --input "$RUN_DIR/tx-other.json" --json
  "$V" drive --run-dir "$RUN_DIR" --label query-03-search -- tx search --env test --query 驗證便當 --json
  "$V" drive --run-dir "$RUN_DIR" --label query-03-delete -- tx delete --env test --id verify-lunch --json
  expect_exit 1 "$V" drive --run-dir "$RUN_DIR" --label query-03-get -- tx get --env test --id verify-lunch --json
  jq -e --argjson v "$BASE_VER" '.data | .ledger_version == $v + 1 and (.idempotent_replay | not) and .changed_transaction_ids == ["verify-lunch"] and .transaction.account_delta_milli == -135000' "$EVIDENCE_DIR/query-03-add.json"
  jq -e --argjson v "$BASE_VER" '.data | .ledger_version == $v + 1 and .idempotent_replay and .changed_transaction_ids == []' "$EVIDENCE_DIR/query-03-retry.json"
  jq -e '.error.code == "VERSION_CONFLICT"' "$EVIDENCE_DIR/query-03-clash.json"
  jq -e '[.data.transactions[] | [.id, .subcat_amount_milli]] == [["verify-lunch", 150000]]' "$EVIDENCE_DIR/query-03-search.json"
  jq -e '.error.code == "NOT_FOUND"' "$EVIDENCE_DIR/query-03-get.json"
  ```

- **Record income, transfer, exchange, and investment sale.** Each exits `0`. All 3 two-account kinds are stored as `kind: "transfer"`.

  ```bash
  echo '{"id": "verify-income", "kind": "income", "date": "2026-11-12", "item": "獎金", "subcategory_id": "salary", "account_id": "bank", "amount_milli": 1000000}' > "$RUN_DIR/income.json"
  echo '{"id": "verify-transfer", "kind": "transfer", "date": "2026-11-12", "account_id": "bank", "to_account_id": "cash", "amount_milli": 3000000}' > "$RUN_DIR/transfer.json"
  echo '{"id": "verify-exchange", "kind": "exchange", "date": "2026-11-12", "account_id": "bank", "to_account_id": "bank-jpy", "amount_milli": 2150000, "to_amount_milli": 10000000}' > "$RUN_DIR/exchange.json"
  echo '{"id": "verify-sale", "kind": "investment_sale", "date": "2026-11-12", "account_id": "broker", "to_account_id": "bank", "amount_milli": 1000000, "to_amount_milli": 1100000}' > "$RUN_DIR/sale.json"
  "$V" drive --run-dir "$RUN_DIR" --label query-04-income -- tx add --env test --input "$RUN_DIR/income.json" --json
  "$V" drive --run-dir "$RUN_DIR" --label query-04-transfer -- tx add --env test --input "$RUN_DIR/transfer.json" --json
  "$V" drive --run-dir "$RUN_DIR" --label query-04-exchange -- tx add --env test --input "$RUN_DIR/exchange.json" --rate JPY:2026-11-12=0.21 --json
  "$V" drive --run-dir "$RUN_DIR" --label query-04-sale -- tx add --env test --input "$RUN_DIR/sale.json" --json
  jq -e '.data.transaction | .kind == "income" and .account_delta_milli == 1000000' "$EVIDENCE_DIR/query-04-income.json"
  jq -se 'all(.[]; .outcome == "ok" and .data.transaction.kind == "transfer")' "$EVIDENCE_DIR/query-04-transfer.json" "$EVIDENCE_DIR/query-04-exchange.json" "$EVIDENCE_DIR/query-04-sale.json"
  jq -e '.data.transaction | .to_account.id == "bank-jpy" and .to_account_delta_milli == 10000000' "$EVIDENCE_DIR/query-04-exchange.json"
  ```

- **Record and settle a foreign amount.** JPY on a TWD account is an estimate at the given rate. `settled_home_amount_milli` ends the estimate and keeps the currency and amount. `--offline` without a rate leaves the transaction pending.

  ```bash
  echo '{"id": "verify-jpy", "kind": "expense", "date": "2026-11-10", "item": "外幣午餐", "subcategory_id": "lunch", "account_id": "bank", "payment_method": "card", "currency": "JPY", "amount_milli": 1000000}' > "$RUN_DIR/jpy.json"
  jq -c '.settled_home_amount_milli = 215000' "$RUN_DIR/jpy.json" > "$RUN_DIR/jpy-settled.json"
  jq -c '.id = "verify-pending" | .currency = "USD" | .amount_milli = 10000' "$RUN_DIR/jpy.json" > "$RUN_DIR/usd.json"
  "$V" drive --run-dir "$RUN_DIR" --label query-05-estimate -- tx add --env test --input "$RUN_DIR/jpy.json" --rate JPY:2026-11-10=0.21 --json
  "$V" drive --run-dir "$RUN_DIR" --label query-05-settled -- tx edit --env test --id verify-jpy --input "$RUN_DIR/jpy-settled.json" --rate JPY:2026-11-10=0.21 --json
  "$V" drive --run-dir "$RUN_DIR" --label query-05-offline -- tx add --env test --input "$RUN_DIR/usd.json" --offline --json
  jq -e '.data.transaction | .is_estimate and (.pending_fill | not) and .market_rate == 0.21 and .subcat_amount_milli == 210000' "$EVIDENCE_DIR/query-05-estimate.json"
  jq -e '.data.transaction | (.is_estimate | not) and .subcat_amount_milli == 215000 and .orig_currency == "JPY" and .orig_amount_milli == 1000000' "$EVIDENCE_DIR/query-05-settled.json"
  jq -e '.data.transaction | .is_estimate and .pending_fill and .market_rate == null' "$EVIDENCE_DIR/query-05-offline.json"
  ```

- **Count cash and read balances.** After the count, the balance in `count` mode equals the actual amount. The difference goes to the system subcategory `unrecorded-expense`.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label query-06-count-add -- tx cash-count add --env test --id verify-count --account cash --date 2026-11-12 --actual-amount-milli 26000000 --json
  "$V" drive --run-dir "$RUN_DIR" --label query-06-count-edit -- tx cash-count edit --env test --id verify-count --actual-amount-milli 26100000 --json
  "$V" drive --run-dir "$RUN_DIR" --label query-06-balance -- account balance --env test --id cash --date 2026-11-12 --mode count --json
  "$V" drive --run-dir "$RUN_DIR" --label query-06-balance-excl -- account balance --env test --id cash --date 2026-11-12 --mode count --exclude-tx verify-count --json
  "$V" drive --run-dir "$RUN_DIR" --label query-06-cost -- account balance --env test --id broker --date 2026-11-12 --mode cost --json
  "$V" drive --run-dir "$RUN_DIR" --label query-06-count-delete -- tx cash-count delete --env test --id verify-count --json
  jq -e '.data.transaction | .kind == "cash_count" and .actual_amount_milli == 26000000 and .subcategory.id == "unrecorded-expense"' "$EVIDENCE_DIR/query-06-count-add.json"
  jq -e '.data.balance_milli == 26100000' "$EVIDENCE_DIR/query-06-balance.json"
  jq -e '.data.balance_milli != 26100000' "$EVIDENCE_DIR/query-06-balance-excl.json"
  jq -e '.data.mode == "cost" and .data.balance_milli > 0' "$EVIDENCE_DIR/query-06-cost.json"
  ```

- **Manage a payment account.** The opening balance change shows up in `account detail`. An archived account moves to `data.archived` in `account list`.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label query-07-add -- account add --env test --id verify-bank --name 驗證帳戶 --kind bank --opening-date 2026-11-01 --opening-amount-milli 1000000 --json
  "$V" drive --run-dir "$RUN_DIR" --label query-07-opening -- tx opening-balance set --env test --account verify-bank --date 2026-10-15 --amount-milli 2000000 --json
  "$V" drive --run-dir "$RUN_DIR" --label query-07-edit -- account edit --env test --id verify-bank --name 驗證帳戶二 --icon wallet --json
  "$V" drive --run-dir "$RUN_DIR" --label query-07-detail -- account detail --env test --id verify-bank --json
  "$V" drive --run-dir "$RUN_DIR" --label query-07-archive -- account archive --env test --id verify-bank --json
  "$V" drive --run-dir "$RUN_DIR" --label query-07-list -- account list --env test --json
  "$V" drive --run-dir "$RUN_DIR" --label query-07-unarchive -- account unarchive --env test --id verify-bank --json
  jq -e '.data | .account.name == "驗證帳戶二" and .account.balance_milli == 2000000 and .account.opening_date == "2026-10-15" and .opening_balance.id == "opening-balance-verify-bank"' "$EVIDENCE_DIR/query-07-detail.json"
  jq -e '.data | any(.archived[]; .id == "verify-bank") and all(.cash_and_bank[]; .id != "verify-bank")' "$EVIDENCE_DIR/query-07-list.json"
  jq -e '.data.account.archived | not' "$EVIDENCE_DIR/query-07-unarchive.json"
  ```

- **Manage a main category.** The category goes through add, edit, archive, and unarchive, and `category list` shows the final state.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label query-08-add -- category add --env test --id verify-cat --kind expense --name 驗證主類 --icon gift --json
  "$V" drive --run-dir "$RUN_DIR" --label query-08-edit -- category edit --env test --id verify-cat --name 驗證主類二 --json
  "$V" drive --run-dir "$RUN_DIR" --label query-08-archive -- category archive --env test --id verify-cat --json
  "$V" drive --run-dir "$RUN_DIR" --label query-08-unarchive -- category unarchive --env test --id verify-cat --json
  "$V" drive --run-dir "$RUN_DIR" --label query-08-list -- category list --env test --json
  jq -e '.data.category.archived' "$EVIDENCE_DIR/query-08-archive.json"
  jq -e '.data.categories[] | select(.id == "verify-cat") | .name == "驗證主類二" and .icon == "gift" and (.archived | not)' "$EVIDENCE_DIR/query-08-list.json"
  ```

- **Add a subcategory and reject a stale version.** The first add uses the current version and raises it by 1. Repeating it with the old version exits `1` with `VERSION_CONFLICT`. An add from stdin and an edit follow, and `subcategory list` shows only the 2 accepted ones.

  ```bash
  CUR_VER=$(jq -r '.data.ledger_version' "$EVIDENCE_DIR/query-08-list.json")
  echo '{"id": "verify-snack", "category": "food", "name": "點心測試", "icon": "coffee", "swatch": 3}' > "$RUN_DIR/subcategory.json"
  "$V" drive --run-dir "$RUN_DIR" --label query-09-add -- subcategory add --env test --id verify-late --category 飲食 --name 宵夜測試 --icon utensils --swatch 2 --expected-version "$CUR_VER" --json
  expect_exit 1 "$V" drive --run-dir "$RUN_DIR" --label query-09-stale -- subcategory add --env test --id verify-stale --category 飲食 --name 不該成功 --icon utensils --swatch 2 --expected-version "$CUR_VER" --json
  "$V" drive --run-dir "$RUN_DIR" --label query-09-input --stdin-file "$RUN_DIR/subcategory.json" -- subcategory add --env test --input - --json
  "$V" drive --run-dir "$RUN_DIR" --label query-09-edit -- subcategory edit --env test --id verify-late --swatch 5 --json
  "$V" drive --run-dir "$RUN_DIR" --label query-09-archive -- subcategory archive --env test --id verify-snack --json
  "$V" drive --run-dir "$RUN_DIR" --label query-09-unarchive -- subcategory unarchive --env test --id verify-snack --json
  "$V" drive --run-dir "$RUN_DIR" --label query-09-list -- subcategory list --env test --json
  jq -e --argjson v "$CUR_VER" '.sync == null and .data.ledger_version == $v + 1 and .data.subcategory.category_id == "food" and .data.subcategory.swatch == 2' "$EVIDENCE_DIR/query-09-add.json"
  jq -e '.error.code == "VERSION_CONFLICT"' "$EVIDENCE_DIR/query-09-stale.json"
  jq -e '[.data.subcategories[] | select(.id | startswith("verify-")) | [.id, .swatch, .archived]] | sort == [["verify-late", 5, false], ["verify-snack", 3, false]]' "$EVIDENCE_DIR/query-09-list.json"
  ```

- **Manage merchants and tags.** The lists show the edited names with `use_count` 0.

  ```bash
  "$V" drive --run-dir "$RUN_DIR" --label query-10-merchant-add -- merchant add --env test --id verify-shop --name 驗證店家 --json
  "$V" drive --run-dir "$RUN_DIR" --label query-10-merchant-edit -- merchant edit --env test --id verify-shop --name 驗證店家二 --json
  "$V" drive --run-dir "$RUN_DIR" --label query-10-tag-add -- tag add --env test --id verify-tag --name 驗證標籤 --json
  "$V" drive --run-dir "$RUN_DIR" --label query-10-tag-edit -- tag edit --env test --id verify-tag --name 驗證標籤二 --json
  "$V" drive --run-dir "$RUN_DIR" --label query-10-merchants -- merchant list --env test --json
  "$V" drive --run-dir "$RUN_DIR" --label query-10-tags -- tag list --env test --json
  jq -e '.data.merchants[] | select(.id == "verify-shop") | .name == "驗證店家二" and .use_count == 0' "$EVIDENCE_DIR/query-10-merchants.json"
  jq -e '.data.tags[] | select(.id == "verify-tag") | .name == "驗證標籤二" and .use_count == 0' "$EVIDENCE_DIR/query-10-tags.json"
  ```

- **Set and clear the budget.** `budget get` reports the new limits, and after `budget clear` the total limit is 0.

  ```bash
  echo '{"total_milli": 50000000, "categories": [{"category_id": "food", "limit_milli": 15000000}]}' > "$RUN_DIR/budget.json"
  "$V" drive --run-dir "$RUN_DIR" --label query-11-set --stdin-file "$RUN_DIR/budget.json" -- budget set --env test --input - --json
  "$V" drive --run-dir "$RUN_DIR" --label query-11-get -- budget get --env test --month 2026-11 --today 2026-11-12 --json
  "$V" drive --run-dir "$RUN_DIR" --label query-11-clear -- budget clear --env test --json
  "$V" drive --run-dir "$RUN_DIR" --label query-11-get-cleared -- budget get --env test --month 2026-11 --today 2026-11-12 --json
  jq -e '.data | .total_limit_milli == 50000000 and .remaining_milli == .total_limit_milli - .total_spent_milli and [.categories[].category_id] == ["food"]' "$EVIDENCE_DIR/query-11-get.json"
  jq -e '.data | .total_limit_milli == 0 and .categories == []' "$EVIDENCE_DIR/query-11-get-cleared.json"
  ```

- **Manage a recurring transaction.** `generate` creates the transaction that is due on 2026-11-20. The rule is then edited, stopped, and resumed.

  ```bash
  echo '{"id": "verify-rule", "kind": "expense", "subcategory_id": "subscriptions", "account_id": "digital", "payment_method": "card", "item": "驗證月費", "amount_milli": 99000, "freq": "monthly", "interval": 1, "month_days": [20], "start_date": "2026-11-01", "end_kind": "never"}' > "$RUN_DIR/rule.json"
  echo '{"amount_milli": 109000}' > "$RUN_DIR/rule-edit.json"
  "$V" drive --run-dir "$RUN_DIR" --label query-12-add -- recurring add --env test --input "$RUN_DIR/rule.json" --json
  "$V" drive --run-dir "$RUN_DIR" --label query-12-generate -- recurring generate --env test --today 2026-11-20 --json
  "$V" drive --run-dir "$RUN_DIR" --label query-12-search -- tx search --env test --query 驗證月費 --json
  "$V" drive --run-dir "$RUN_DIR" --label query-12-edit -- recurring edit --env test --id verify-rule --input "$RUN_DIR/rule-edit.json" --json
  "$V" drive --run-dir "$RUN_DIR" --label query-12-stop -- recurring stop --env test --id verify-rule --json
  "$V" drive --run-dir "$RUN_DIR" --label query-12-resume -- recurring resume --env test --id verify-rule --json
  "$V" drive --run-dir "$RUN_DIR" --label query-12-list -- recurring list --env test --json
  jq -e '.data.today == "2026-11-20" and .data.generated_count >= 1' "$EVIDENCE_DIR/query-12-generate.json"
  jq -e '[.data.transactions[] | [.recurring_id, .scheduled_date, .subcat_amount_milli]] == [["verify-rule", "2026-11-20", 99000]]' "$EVIDENCE_DIR/query-12-search.json"
  jq -e '.data.recurring.stopped' "$EVIDENCE_DIR/query-12-stop.json"
  jq -e '.data.recurring[] | select(.id == "verify-rule") | .amount_milli == 109000 and (.stopped | not) and .resumed_from != null' "$EVIDENCE_DIR/query-12-list.json"
  ```

- **Get and fill market rates (needs internet access).** The single lookup returns 1 positive rate, and the batch returns 1 for each query in order. `rate fill` fills the seeded pending transactions and `verify-pending`, and nothing stays pending.

  ```bash
  echo '{"queries": [{"currency": "JPY", "date": "2026-11-10"}, {"currency": "USD", "date": "2026-11-10"}]}' > "$RUN_DIR/rates.json"
  "$V" drive --run-dir "$RUN_DIR" --label query-13-get -- rate get --env test --currency JPY --date 2026-11-10 --json
  "$V" drive --run-dir "$RUN_DIR" --label query-13-get-many --stdin-file "$RUN_DIR/rates.json" -- rate get --env test --input - --json
  "$V" drive --run-dir "$RUN_DIR" --label query-13-fill -- rate fill --env test --json
  "$V" drive --run-dir "$RUN_DIR" --label query-13-pending -- tx list --env test --pending-fill true --json
  jq -e '(.data.rates | length) == 1 and (.data.rates[0] | .currency == "JPY" and .date == "2026-11-10" and (.rate | type == "number" and . > 0) and .error == null)' "$EVIDENCE_DIR/query-13-get.json"
  jq -e '(.data.rates | length) == 2 and [.data.rates[] | [.currency, .date]] == [["JPY", "2026-11-10"], ["USD", "2026-11-10"]] and all(.data.rates[]; (.rate | type == "number" and . > 0) and .error == null)' "$EVIDENCE_DIR/query-13-get-many.json"
  jq -se '.[0].data.rates[0] == .[1].data.rates[0]' "$EVIDENCE_DIR/query-13-get.json" "$EVIDENCE_DIR/query-13-get-many.json"
  jq -e '.data.filled_rates > 0 and .data.remaining_pending == []' "$EVIDENCE_DIR/query-13-fill.json"
  jq -e '.data.transactions == []' "$EVIDENCE_DIR/query-13-pending.json"
  ```

## Gotchas

- `--env` is mandatory for everything except `meta`, `version`, and `help`, and is never read from `KURAMAI_ENV` or `ENV`. Omitting it exits `2` (`USAGE_ERROR`).
- Every amount is an integer in thousandths (`_milli`). 135 TWD is `135000`.
- `--input` is mutually exclusive with the field flags of the same command. Passing both exits `2`. `tx add`, `tx edit`, `budget set`, `recurring add`, and `recurring edit` have no field flags.
- `tx edit` replaces the whole transaction, so send every field. `settled_home_amount_milli` is the exception. If it is omitted, the account, date, currency, and amount are unchanged, and the edited transaction still uses estimate mode, the actual TWD amount stays. An explicit `null` clears it, and the transaction is an estimate again. Switching `payment_method` to `epay` leaves estimate mode, so the settlement is dropped and `home_amount_milli` is required. An edit that keeps the date and currency also keeps the stored market rate. `recurring edit` and the settings edits change only the given fields.
- `subcategory add --category` accepts a name or an ID. `其他` exists for both `expense` and `income`, so that name also needs `--kind`.
- `--icon` must be listed in `meta`'s `icons`. Rule violations such as `INVALID_ICON` exit `2`, not `1`.
- A foreign-currency write looks up the market rate on the internet only when the required rate is not already present. `--rate` supplies it, and an edit that keeps the date and currency reuses the rate stored on that transaction. A rate stored on another transaction is not reused. `--offline` prevents the lookup.
- Without `--include-opening`, `tx list` hides opening balances. `--kind opening_balance` lists them even without that flag.
- `sync_status` is `"none"` on a healthy ledger, paired or not. Use `paired` to tell them apart.
- Passing `--sync` without pairing first exits `1` with `SYNC_NOT_PAIRED`.
