export type MonthlySummary = {
  month: string;
  /** 月支出：支出小類分錄的加總。 */
  expense: number;
  /** 月收入：收入小類分錄加總的相反數（收入記在小類上是負的）。 */
  income: number;
  /** 結餘：月收入 − 月支出。 */
  balance: number;
};

/** 某個月（YYYY-MM）的月支出、月收入和結餘，只讀 monthly_summary。 */
export async function loadMonthlySummary(db: D1Database, month: string): Promise<MonthlySummary> {
  const row = await db
    .prepare(
      `SELECT COALESCE(SUM(CASE WHEN a.type = 'expense' THEN s.amount END), 0) AS expense,
              COALESCE(-SUM(CASE WHEN a.type = 'income' THEN s.amount END), 0) AS income
       FROM monthly_summary s
       JOIN accounts a ON a.id = s.account_id
       WHERE s.month = ?`,
    )
    .bind(month)
    .first<{ expense: number; income: number }>();
  const expense = row?.expense ?? 0;
  const income = row?.income ?? 0;
  return { month, expense, income, balance: income - expense };
}
