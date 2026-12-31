# Query ledger and manage categories

Query and category commands let a user inspect sync and ledger status, list recent or month-filtered transactions, inspect existing categories and subcategories, and add a new subcategory with optional optimistic concurrency control.

## Sub-features

- `query-status` reports environment, pairing state, `ledger_version`, `synced_seq`, `pending_changes`, and `sync_status`.
- `query-list` lists transactions with optional `--month YYYY-MM` and `--limit N` filtering in both JSON and text output.
- `categories-list` lists all default and seeded main categories with their nested subcategories (including system and archived flags).
- `categories-add-flags` adds a new subcategory via CLI flags and increments `ledger_version`.
- `categories-add-input` adds a new subcategory via `--input -` JSON on stdin.
- `categories-expected-version` rejects a stale `--expected-version` with `VERSION_CONFLICT` without mutating the ledger.

## How to get to it (user POV)

- Run `kuramai status --env test [--json] [--sync]` in a terminal.
- Run `kuramai list --env test [--month YYYY-MM] [--limit N] [--json] [--sync]` in a terminal.
- Run `kuramai categories list --env test [--json] [--sync]` (or alias `kuramai category list ...`) in a terminal.
- Run `kuramai categories add --env test --category <name|id> --name <name> --icon <icon> --swatch <1-10> [--kind expense|income] [--expected-version N] [--json]` in a terminal.
- Run `kuramai categories add --env test --input <file|-> [--expected-version N] [--json]` in a terminal.

## Driving it with verify-kuramai.sh

Preconditions:

- Launched with `verify-kuramai.sh launch --run-id "$RUN_ID" --seed --today 2026-11-12`.
- `verify-kuramai.sh doctor --run-dir "$RUN_DIR"` reports `DOCTOR_OK`, `ENV=test`, and `LEDGER_VERSION` > 0.
- No subcategory named `宵夜測試` or `點心測試` exists under `飲食` (`food`).

- **Check baseline status.** Inspect the seeded ledger status. Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "query-01-status" -- status --env test --json`. Exit code is `0`; JSON has `outcome == "ok"`, `data.env == "test"`, `data.paired == false`, and `data.ledger_version > 0`. Save `BASE_VER=$(jq -r '.data.ledger_version' "$EVIDENCE_DIR/query-01-status.json")`.
- **List month-filtered transactions.** Query November 2026 transactions with a limit of 5. Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "query-02-list-month" -- list --env test --month 2026-11 --limit 5 --json`. Exit code is `0`; `data.transactions` has 5 entries and every entry's `date` starts with `2026-11`.
- **Verify text output mode.** Run the same list without `--json`. Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "query-03-list-text" -- list --env test --month 2026-11 --limit 3`. Exit code is `0`; stdout prints 3 tab-separated transaction rows with date, kind, subcategory, item, amount/currency, and account.
- **List categories before mutation.** Inspect current categories. Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "query-04-categories-before" -- categories list --env test --json`. Exit code is `0`; `data.categories` includes `food` (`飲食`) and neither `宵夜測試` nor `點心測試` is present.
- **Add subcategory via flags.** Add `宵夜測試` under `飲食` using `--expected-version "$BASE_VER"`. Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "query-05-add-flags" -- categories add --env test --category "飲食" --name "宵夜測試" --icon "utensils" --swatch 2 --expected-version "$BASE_VER" --json`. Exit code is `0`; `data.ledger_version == BASE_VER + 1`, `sync == null`, and `data.subcategory` contains a UUID `id`, `category_id == "food"`, `name == "宵夜測試"`, and `swatch == 2`.
- **Reject stale optimistic version.** Attempt a write using the old `$BASE_VER`. Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "query-06-stale-version" -- categories add --env test --category "飲食" --name "不該成功" --icon "utensils" --swatch 2 --expected-version "$BASE_VER" --json`. Exit code is `1`; JSON has `outcome == "error"` and `error.code == "VERSION_CONFLICT"`.
- **Add subcategory via stdin JSON.** Write `{"category":"food","name":"點心測試","icon":"coffee","swatch":3}` to `$RUN_DIR/add-sub.json` and run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "query-07-add-input" --stdin-file "$RUN_DIR/add-sub.json" -- categories add --env test --input - --json`. Exit code is `0`; `data.ledger_version == BASE_VER + 2` and `data.subcategory.name == "點心測試"`.
- **Confirm persistence from a second read-only view.** Re-read categories and status. Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "query-08-categories-after" -- categories list --env test --json` and `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "query-09-status-after" -- status --env test --json`. Exit code is `0`; `categories list` shows both `宵夜測試` and `點心測試` under `food` without `不該成功`, and `status` shows `ledger_version == BASE_VER + 2`.

## Gotchas

- `--env` is always mandatory and never read from `KURAMAI_ENV` or `ENV`; omitting it exits `2` (`USAGE_ERROR`).
- `--input` is mutually exclusive with `--category`, `--kind`, `--name`, `--icon`, and `--swatch`. Passing both exits `2`.
- Main category `其他` exists for both `expense` and `income`; targeting it by name requires `--kind expense` or `--kind income` to disambiguate.
- `--icon` must be an icon name in `rules.Icons` (for example `utensils`, `coffee`, `wallet`); invalid icons fail with `INVALID_ICON`.
- Passing `--sync` without pairing credentials first fails with `SYNC_NOT_PAIRED` (exit `1`).
