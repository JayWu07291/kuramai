# Export CSV and backup database

Export and backup let a user produce a 12-column UTF-8 (without BOM) transaction CSV for external analysis and a full SQLite `.db` snapshot backup file from the local ledger.

## Sub-features

- `export-csv` writes all exportable transactions to a 12-column UTF-8 CSV file without BOM and reports the exported row count and `ledger_version`.
- `backup-db` writes a consistent SQLite database snapshot to the requested `--out` path with mode `0600` and reports byte size and `ledger_version`.

## How to get to it (user POV)

- Run `kuramai export csv --env test --out <path> [--json]` in a terminal.
- Run `kuramai backup --env test --out <path> [--json]` in a terminal.

## Driving it with verify-kuramai.sh

Preconditions:

- Launched with `verify-kuramai.sh launch --run-id "$RUN_ID" --seed --today 2026-11-12`.
- `verify-kuramai.sh doctor --run-dir "$RUN_DIR"` reports `DOCTOR_OK` and `LEDGER_VERSION` > 0.
- Output directory `$EVIDENCE_DIR/artifacts` exists (`mkdir -p "$EVIDENCE_DIR/artifacts"`).

- **Export transactions to CSV.** Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "export-01-csv" -- export csv --env test --out "$EVIDENCE_DIR/artifacts/transactions.csv" --json`. Exit code is `0`; JSON has `outcome == "ok"`, `data.count > 0`, and `data.ledger_version` matching `status`.
- **Verify CSV encoding, header, and row count.** Inspect `$EVIDENCE_DIR/artifacts/transactions.csv` directly: confirm the first 3 bytes are NOT UTF-8 BOM (`ef bb bf`), line 1 is `交易日,類型,主類別,子類別,店家,品項,台幣金額,原幣金額,幣別,付款帳戶,標籤,備註`, and parsed CSV record count equals `data.count + 1` (header + rows).
- **Create SQLite backup.** Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh drive --run-dir "$RUN_DIR" --label "export-02-backup" -- backup --env test --out "$EVIDENCE_DIR/artifacts/backup.db" --json`. Exit code is `0`; JSON has `outcome == "ok"`, `data.size_bytes > 0`, and `data.ledger_version` matching `status`.
- **Verify backup file integrity.** Confirm `$EVIDENCE_DIR/artifacts/backup.db` begins with the 16-byte SQLite header (`SQLite format 3\0`), its file size matches `data.size_bytes`, and copying it into a fresh run's `$KURAMAI_DATA_DIR/test.db` lets `kuramai status --env test --json` open it cleanly with the same `ledger_version`.

## Gotchas

- Never place exported `.db` backups inside the Git working tree: `cmd/check privacy-guard` forbids tracked or untracked `.db` files in the repo, and `.gitignore` ignores `*.db`. Always write outputs to `$EVIDENCE_DIR/artifacts` or `$RUN_DIR`.
- Both `export csv` and `backup` require `--out <path>` and fail with exit `2` if omitted.
- `export` currently supports only the `csv` subcommand; any other format exits `2`.
- CSV files may contain multi-line notes; count rows with a real CSV parser (such as Python's `csv.reader`) rather than `wc -l`.
