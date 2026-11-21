export type MonthlySummary = {
  month: string;
  expense: number;
  income: number;
  balance: number;
};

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
