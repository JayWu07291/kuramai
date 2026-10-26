import type { Posting } from "./postings";

export type MonthlySummary = {
  month: string;
  /** 月支出：支出小類分錄的加總。 */
  expense: number;
  /** 月收入：收入小類分錄加總的相反數（收入記在小類上是負的）。 */
  income: number;
  /** 結餘：月收入 − 月支出。 */
  balance: number;
};

/**
 * 把一筆交易的分錄計入交易日所屬月份的彙總。回傳的語句要和寫入交易的語句放在同一個 D1 batch，
 * 交易寫入失敗時彙總也不會被改到。
 */
export function addToMonthlySummary(db: D1Database, date: string, postings: Posting[]): D1PreparedStatement[] {
  const month = date.slice(0, 7);
  return postings.map((p) =>
    db
      .prepare(
        `INSERT INTO monthly_summary (month, account_id, amount) VALUES (?, ?, ?)
         ON CONFLICT (month, account_id) DO UPDATE SET amount = amount + excluded.amount`,
      )
      .bind(month, p.accountId, p.amount),
  );
}

/**
 * 把一筆交易目前存在 D1 的分錄從彙總扣掉（修改前、刪除時），規則和 addToMonthlySummary 一樣。
 * 分錄和交易日在同一個 batch 裡讀，所以讀完交易到寫入之間補算（fillPendingEstimates）改過的金額也扣得到，
 * 不會重複計入。要放在改交易日、刪掉或換掉分錄的語句前面。
 */
export function removeFromMonthlySummary(db: D1Database, txId: string): D1PreparedStatement {
  return db
    .prepare(
      `INSERT INTO monthly_summary (month, account_id, amount)
       SELECT substr(t.date, 1, 7), p.account_id, -p.amount
       FROM postings p JOIN transactions t ON t.id = p.tx_id
       WHERE p.tx_id = ?1
       ON CONFLICT (month, account_id) DO UPDATE SET amount = amount + excluded.amount`,
    )
    .bind(txId);
}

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
