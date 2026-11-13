import { MONTHLY_SUMMARY, selectColumns } from "./tables";
import { ledgerVersionOf, ledgerVersionQuery } from "./transactions";

/**
 * 一個月份的月彙總：每一格（付款帳戶或子類別）和它的值，格式見 `api-examples/monthly-summary-200.json`。
 * 依付款帳戶、子類別排序，記在子類別上的格（payment_account_id 是 null）在前。
 * 帳本版本號和月彙總在同一個 batch 讀，讀到的版本號一定對應這份月彙總。
 */
export async function readMonthlySummary(db: D1Database, month: string) {
  const [ledger, cells] = await db.batch<Record<string, unknown>>([
    ledgerVersionQuery(db),
    db
      .prepare(
        `SELECT ${selectColumns(MONTHLY_SUMMARY, undefined, ["month"])} FROM monthly_summary
         WHERE month = ?1 ORDER BY payment_account_id, subcategory_id`,
      )
      .bind(month),
  ]);
  return { ledgerVersion: ledgerVersionOf(ledger), monthly_summary: cells.results };
}
