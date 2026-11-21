import { rebuildMonthsSql } from "./monthly-summary-sql";
import { ledgerVersionOf, ledgerVersionQuery } from "./transactions";

const monthOf = (date: string) => date.slice(0, 7);

export function rebuildMonths(db: D1Database, dates: Iterable<string>): D1PreparedStatement[] {
  const months = [...new Set([...dates].map(monthOf))].sort();
  if (months.length === 0) return [];
  return rebuildMonthsSql("?1").map((sql) => db.prepare(sql).bind(JSON.stringify(months)));
}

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
