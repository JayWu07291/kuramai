# Import historical transactions

Import lets a user validate and atomically import historical bookkeeping records into an empty ledger from either a Simple Accounting CSV (`import simple-accounting`) or a pre-processed rich JSON file (`import prepared`), creating a local `.bak` backup and an archived zero-balance「簡單記帳」account.

## Sub-features

- `import-simple-preview` validates CSV columns, amounts, dates, and category mappings without modifying the ledger.
- `import-simple-commit` atomically imports mapped CSV rows, writes a `.bak` backup, and leaves「簡單記帳」archived with zero balance.
- `import-prepared-preview` validates a prepared JSON file (including custom subcategories, merchants, tags, and transactions) offline without modifying the ledger.
- `import-prepared-commit` atomically creates declared settings and transactions in the archived「簡單記帳」account.
- `import-nonempty-refusal` refuses a second import once the ledger already has live non-opening transactions.

## How to get to it (user POV)

- Run `kuramai import simple-accounting --env test --file <csv> --map <json> --preview [--json]` in a terminal.
- Run `kuramai import simple-accounting --env test --file <csv> --map <json> [--sync] [--json]` in a terminal.
- Run `kuramai import prepared --env test --file <json> --preview [--json]` in a terminal.
- Run `kuramai import prepared --env test --file <json> [--sync] [--json]` in a terminal.

## Driving it with verify-kuramai.sh

Preconditions:

- Launched WITHOUT `--seed` (`verify-kuramai.sh launch --run-id "$RUN_ID"`) so `$KURAMAI_DATA_DIR/test.db` has zero live transactions (`ledger_version == 0`).
- `verify-kuramai.sh doctor --run-dir "$RUN_DIR"` reports `DOCTOR_OK` and `LEDGER_VERSION=0`.
- Create fixture files inside `$RUN_DIR`:
  - `$RUN_DIR/simple.csv` with header `日期,時間,類型,大分類,小分類,細分類,金額,備註` and two rows: `2026-10-01,12:00,支出,飲食,午餐,,180,小籠包` and `2026-10-02,09:00,收入,薪水,正職,,50000,十月薪水`.
  - `$RUN_DIR/map.json` mapping `expense`/`飲食`/`午餐`/`` to `lunch` and `income`/`薪水`/`正職`/`` to `salary` (verify valid default subcategory IDs from `categories list --env test --json` first).
  - `$RUN_DIR/prepared.json` (`version: 1`) declaring one new subcategory, one merchant, one tag, and two transactions referencing them.

- **Preview prepared JSON without mutating ledger.** Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "import-01-prepared-preview" -- import prepared --env test --file "$RUN_DIR/prepared.json" --preview --json`. Exit code is `0`; JSON reports expected `transaction_count`, `expense_total_milli`, `income_total_milli`, and `opening_balance_milli`.
- **Confirm preview did not write or back up.** Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "import-02-status-after-preview" -- status --env test --json` and check `ls "$KURAMAI_DATA_DIR"/*.bak 2>/dev/null || true`. `ledger_version` is still `0` and zero `.bak` files exist.
- **Commit prepared import atomically.** Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "import-03-prepared-commit" -- import prepared --env test --file "$RUN_DIR/prepared.json" --json`. Exit code is `0`; JSON returns `backup_path`, `ledger_version > 0`, and added setting counts.
- **Verify side effects and read-back.** Confirm the `.bak` file at `data.backup_path` exists on disk and is non-empty. Then run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "import-04-list-after" -- list --env test --json` and `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "import-05-categories-after" -- categories list --env test --json`. Exit code is `0`; all imported transactions appear under account `簡單記帳` with their merchant, tags, and note, and the declared subcategory is present.
- **Refuse duplicate import on non-empty ledger.** Attempt to import `$RUN_DIR/simple.csv` into the now non-empty ledger. Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "import-06-refuse-nonempty" -- import simple-accounting --env test --file "$RUN_DIR/simple.csv" --map "$RUN_DIR/map.json" --json`. Exit code is `1`; `outcome == "error"` and the error reports that live non-opening transactions already exist.
- **Prove simple-accounting commit in a fresh run.** Start a separate empty run (`--run-id "${RUN_ID}-simple"`), run `--preview` first, verify zero mutations, then commit `import simple-accounting --env test --file ... --map ... --json`, confirm `.bak` creation and `list --env test --json` read-back, and clean up the second run.

## Gotchas

- Both `import simple-accounting` and `import prepared` reject any ledger that already contains live non-opening transactions; never run them against a `--seed` run when proving commit behavior.
- `--preview` and `--sync` are mutually exclusive and fail with exit `2` (`USAGE_ERROR`).
- `import prepared --preview` validates against default settings (`rules.DefaultSettings()`), not custom categories already saved in `test.db`; formal import re-validates against the actual ledger settings.
- In `import simple-accounting`, unmapped or multi-mapped `(kind, major, minor, detail)` tuples succeed in `--preview` (listing the issues in `data.unmapped` / `data.multi_mapped`) but fail with exit `2` on actual commit.
- `import prepared` decodes JSON strictly (`DisallowUnknownFields`); any extra key in the top-level object or in a transaction fails with exit `2`.
