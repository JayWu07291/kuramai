import { type Currency, estimate, HOME_CURRENCY } from "./currency";
import { rateFor } from "./fx-rate";
import { fillPendingFxCosts } from "./ledger-write";

// 測試和 index.ts 從這裡拿匯率模組。
export { currencyApi, FX_TIMEOUT_MS, type FxSource, rateFor, setFxSource } from "./fx-rate";

type PendingRow = { id: number; orig_currency: Currency; orig_amount: number; date: string };

/**
 * 補算之前抓不到匯率的估算金額：分錄填上金額和匯率，月份彙總加上新的金額。
 * 讀取交易和彙總前呼叫。每個分錄放在同一個 batch 裡先加彙總、再填金額，兩個語句都只在分錄還沒補算、
 * 交易沒刪除時生效，同時有兩個請求在補算也不會重複計入。
 * 外幣帳戶上的估算會牽動之後的換匯成本，改成整個帳戶重算（fillPendingFxCosts）。
 */
export async function fillPendingEstimates(db: D1Database): Promise<void> {
  await fillPendingFxCosts(db);
  const { results } = await db
    .prepare(
      `SELECT p.id, p.orig_currency, p.orig_amount, t.date
       FROM postings p JOIN transactions t ON t.id = p.tx_id
       WHERE p.is_estimate = 1 AND p.fx_rate IS NULL AND p.orig_currency IS NOT NULL AND t.deleted_at IS NULL
         AND NOT EXISTS (
           SELECT 1 FROM postings q JOIN accounts a ON a.id = q.account_id
           WHERE q.tx_id = p.tx_id AND a.type = 'asset' AND a.currency != '${HOME_CURRENCY}'
         )`,
    )
    .all<PendingRow>();
  if (results.length === 0) return;

  const rates = new Map<string, number | null>();
  const statements: D1PreparedStatement[] = [];
  for (const p of results) {
    const key = `${p.orig_currency} ${p.date}`;
    if (!rates.has(key)) rates.set(key, await rateFor(db, p.orig_currency, p.date));
    const rate = rates.get(key);
    if (rate == null) continue;
    const amount = estimate(p.orig_amount, rate);
    const stillPending = `p.id = ?1 AND p.fx_rate IS NULL AND t.deleted_at IS NULL`;
    statements.push(
      db
        .prepare(
          `INSERT INTO monthly_summary (month, account_id, amount)
           SELECT substr(t.date, 1, 7), p.account_id, ?2
           FROM postings p JOIN transactions t ON t.id = p.tx_id
           WHERE ${stillPending}
           ON CONFLICT (month, account_id) DO UPDATE SET amount = amount + excluded.amount`,
        )
        .bind(p.id, amount),
      db
        .prepare(
          `UPDATE postings SET amount = ?2, fx_rate = ?3
           WHERE id IN (SELECT p.id FROM postings p JOIN transactions t ON t.id = p.tx_id WHERE ${stillPending})`,
        )
        .bind(p.id, amount, rate),
    );
  }
  if (statements.length > 0) await db.batch(statements);
}
