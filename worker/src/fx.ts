import { type Currency, estimate, HOME_CURRENCY } from "./currency";

/**
 * 匯率模組：輸入幣別和交易日，回傳 1 單位外幣等於多少台幣。失敗時丟出錯誤。
 * Worker 的 API 測試換成假的版本（#1 規格的「接縫 1」）。
 */
export type FxSource = (currency: string, date: string) => Promise<number>;

/**
 * open.er-api.com：不需要 API 金鑰、有 TWD。免費版只有最新匯率，所以 date 只用來快取：
 * 交易日當天第一次問到時的匯率，就是那一天的匯率。
 */
export const openErApi: FxSource = async (currency) => {
  const res = await fetch(`https://open.er-api.com/v6/latest/${currency}`);
  if (!res.ok) throw new Error(`open.er-api.com 回傳 ${res.status}`);
  const body = (await res.json()) as { result?: string; rates?: Record<string, number> };
  const rate = body.rates?.[HOME_CURRENCY];
  if (body.result !== "success" || typeof rate !== "number" || !(rate > 0)) {
    throw new Error(`open.er-api.com 沒有 ${currency} 對 ${HOME_CURRENCY} 的匯率`);
  }
  return rate;
};

let source: FxSource = openErApi;

/** 換掉匯率模組，回傳原本的那個。只有測試用。 */
export function setFxSource(next: FxSource): FxSource {
  const previous = source;
  source = next;
  return previous;
}

/**
 * 這個幣別在交易日對台幣的匯率。先查 fx_rates，沒有才向外部抓，抓到就存起來，
 * 所以同一天同一個幣別只抓一次。抓失敗時回傳 null，不存。
 */
export async function rateFor(db: D1Database, currency: Currency, date: string): Promise<number | null> {
  if (currency === HOME_CURRENCY) return 1;
  const cached = () =>
    db.prepare("SELECT rate FROM fx_rates WHERE currency = ? AND date = ?").bind(currency, date).first<number>("rate");
  const stored = await cached();
  if (stored !== null) return stored;

  let rate: number;
  try {
    rate = await source(currency, date);
  } catch (err) {
    console.warn(`抓不到 ${currency} ${date} 的匯率`, err);
    return null;
  }
  // 兩個請求同時抓到時，以先存進去的為準，同一天的交易才會用同一個匯率。
  await db
    .prepare("INSERT OR IGNORE INTO fx_rates (currency, date, rate, fetched_at) VALUES (?, ?, ?, ?)")
    .bind(currency, date, rate, new Date().toISOString())
    .run();
  return (await cached()) ?? rate;
}

type PendingRow = { id: number; orig_currency: Currency; orig_amount: number; date: string };

/**
 * 補算之前抓不到匯率的估算金額：分錄填上金額和匯率，月份彙總加上新的金額。
 * 讀取交易和彙總前呼叫。每個分錄放在同一個 batch 裡先加彙總、再填金額，兩個語句都只在分錄還沒補算、
 * 交易沒刪除時生效，同時有兩個請求在補算也不會重複計入。
 */
export async function fillPendingEstimates(db: D1Database): Promise<void> {
  const { results } = await db
    .prepare(
      `SELECT p.id, p.orig_currency, p.orig_amount, t.date
       FROM postings p JOIN transactions t ON t.id = p.tx_id
       WHERE p.is_estimate = 1 AND p.fx_rate IS NULL AND p.orig_currency IS NOT NULL AND t.deleted_at IS NULL`,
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
