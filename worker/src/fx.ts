import { type Currency, estimate, HOME_CURRENCY } from "./currency";
import { fillPendingFxCosts } from "./fx-cost";

/**
 * 匯率模組：輸入幣別和交易日，回傳 1 單位外幣等於多少台幣。失敗時丟出錯誤；signal 中止時（逾時）停止請求。
 * Worker 的 API 測試換成假的版本（#1 規格的「接縫 1」）。
 */
export type FxSource = (currency: string, date: string, signal: AbortSignal) => Promise<number>;

/** 向外部抓匯率最多等多久，超過就當作抓不到，讀取不會一直卡住。 */
export const FX_TIMEOUT_MS = 3000;

/** 抓失敗後多久內不再向外部抓同一個幣別和交易日。 */
const FX_BACKOFF_MS = 10 * 60_000;

const JSDELIVR = "https://cdn.jsdelivr.net/npm/@fawazahmed0/currency-api";

/** 同一份資料的兩個來源：jsDelivr 失敗時改用 pages.dev。tag 是 YYYY-MM-DD 或 latest。 */
const mirrors = (tag: string, code: string) => [
  `${JSDELIVR}@${tag}/v1/currencies/${code}.min.json`,
  `https://${tag}.currency-api.pages.dev/v1/currencies/${code}.min.json`,
];

/** 每個來源都回 404：那一天沒有資料（早於 2024-03，或當天的還沒發布）。 */
class NoSnapshot extends Error {}

/** 依序試每個來源，回傳第一個抓到的匯率。 */
async function fetchRate(urls: string[], code: string, signal: AbortSignal): Promise<number> {
  let notFound = 0;
  let lastError: unknown;
  for (const url of urls) {
    try {
      const res = await fetch(url, { signal });
      if (res.status === 404) {
        notFound++;
        continue;
      }
      if (!res.ok) throw new Error(`${url} 回傳 ${res.status}`);
      const body = (await res.json()) as Record<string, Record<string, number> | undefined>;
      const rate = body[code]?.[HOME_CURRENCY.toLowerCase()];
      if (typeof rate !== "number" || !(rate > 0)) throw new Error(`${url} 沒有 ${code} 對 ${HOME_CURRENCY} 的匯率`);
      return rate;
    } catch (err) {
      if (signal.aborted) throw err;
      lastError = err;
    }
  }
  if (notFound === urls.length) throw new NoSnapshot(`${urls[0]} 沒有資料`);
  throw lastError;
}

/**
 * fawazahmed0 currency-api：不需要 API 金鑰、有 TWD、每天一份快照，可以指定日期。
 * 過去的交易日用那一天的匯率；今天、未來，或那一天沒有快照時用最新匯率。
 * 那一天的快照抓不到但不是沒有資料（例如連不上）時丟出錯誤，不拿今天的匯率頂替，之後補算時再抓。
 */
export const currencyApi: FxSource = async (currency, date, signal) => {
  const code = currency.toLowerCase();
  const today = new Date().toISOString().slice(0, 10);
  if (date < today) {
    try {
      return await fetchRate(mirrors(date, code), code, signal);
    } catch (err) {
      if (!(err instanceof NoSnapshot)) throw err;
    }
  }
  return fetchRate(mirrors("latest", code), code, signal);
};

let source: FxSource = currencyApi;

/** 換掉匯率模組，回傳原本的那個。只有測試用。 */
export function setFxSource(next: FxSource): FxSource {
  const previous = source;
  source = next;
  return previous;
}

/** 呼叫匯率模組，超過 FX_TIMEOUT_MS 就當作失敗（匯率模組沒理會 signal 也一樣）。 */
async function fetchWithTimeout(currency: Currency, date: string): Promise<number> {
  const signal = AbortSignal.timeout(FX_TIMEOUT_MS);
  const timedOut = new Promise<never>((_, reject) => {
    signal.addEventListener("abort", () => reject(signal.reason), { once: true });
  });
  return Promise.race([source(currency, date, signal), timedOut]);
}

/**
 * 這個幣別在交易日對台幣的匯率。先查 fx_rates，沒有才向外部抓，抓到就存起來，
 * 所以同一天同一個幣別只抓一次。抓失敗或逾時時回傳 null，不存匯率，記下失敗的時間：
 * 10 分鐘內同一個幣別和交易日直接回傳 null，不再向外部抓。
 */
export async function rateFor(db: D1Database, currency: Currency, date: string): Promise<number | null> {
  if (currency === HOME_CURRENCY) return 1;
  const cached = () =>
    db.prepare("SELECT rate FROM fx_rates WHERE currency = ? AND date = ?").bind(currency, date).first<number>("rate");
  const stored = await cached();
  if (stored !== null) return stored;

  const backingOff = await db
    .prepare("SELECT 1 FROM fx_failures WHERE currency = ? AND date = ? AND failed_at > ?")
    .bind(currency, date, new Date(Date.now() - FX_BACKOFF_MS).toISOString())
    .first();
  if (backingOff) return null;

  let rate: number;
  try {
    rate = await fetchWithTimeout(currency, date);
  } catch (err) {
    console.warn(`抓不到 ${currency} ${date} 的匯率`, err);
    await db
      .prepare("INSERT OR REPLACE INTO fx_failures (currency, date, failed_at) VALUES (?, ?, ?)")
      .bind(currency, date, new Date().toISOString())
      .run();
    return null;
  }
  // 兩個請求同時抓到時，以先存進去的為準，同一天的交易才會用同一個匯率。
  await db.batch([
    db
      .prepare("INSERT OR IGNORE INTO fx_rates (currency, date, rate, fetched_at) VALUES (?, ?, ?, ?)")
      .bind(currency, date, rate, new Date().toISOString()),
    db.prepare("DELETE FROM fx_failures WHERE currency = ? AND date = ?").bind(currency, date),
  ]);
  return (await cached()) ?? rate;
}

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
