import { rebuildMonthsSql } from "./monthly-summary-sql";
import { ledgerVersionOf, ledgerVersionQuery } from "./transactions";

// 月彙總（ADR-0010）：Worker 在寫入送出的同一個 batch 從分錄加總，不由送出寫入，也不在匯出中（tables.ts 的 NOT_WRITTEN_BY_COMMIT）。

/** 交易日（YYYY-MM-DD）所在的月份。 */
const monthOf = (date: string) => date.slice(0, 7);

/**
 * 重算 dates 所在月份的語句，放在寫入送出的 batch 中交易列和分錄的後面：都寫完後才加總。
 * 呼叫的一方傳這次送出的每筆交易（目標交易和連帶交易）送出前和送出後的交易日，Worker 整月重算這些月份。
 */
export function rebuildMonths(db: D1Database, dates: Iterable<string>): D1PreparedStatement[] {
  const months = [...new Set([...dates].map(monthOf))].sort();
  if (months.length === 0) return [];
  return rebuildMonthsSql("?1").map((sql) => db.prepare(sql).bind(JSON.stringify(months)));
}

/**
 * 一個月份的月彙總：每一格（付款帳戶或子類別）和它的值，格式見 `api-examples/monthly-summary-200.json`。
 * 沒有分錄的格沒有列，讀取方把它當成 0。依付款帳戶、子類別排序，記在子類別上的格（payment_account_id 是 null）在前。
 * 帳本版本號和月彙總在同一個 batch 讀，讀到的版本號一定對應這份月彙總。
 */
export async function readMonthlySummary(db: D1Database, month: string) {
  const [ledger, cells] = await db.batch<Record<string, unknown>>([
    ledgerVersionQuery(db),
    db
      .prepare(
        `SELECT payment_account_id, subcategory_id, amount, orig_amount FROM monthly_summary
         WHERE month = ?1 ORDER BY payment_account_id, subcategory_id`,
      )
      .bind(month),
  ]);
  return { ledgerVersion: ledgerVersionOf(ledger), monthly_summary: cells.results };
}
