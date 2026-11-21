import { type Currency, HOME_CURRENCY } from "./currency";

export type FxSource = (currency: string, date: string, signal: AbortSignal) => Promise<number>;

export const FX_TIMEOUT_MS = 3000;

const FX_BACKOFF_MS = 10 * 60_000;

const JSDELIVR = "https://cdn.jsdelivr.net/npm/@fawazahmed0/currency-api";

const mirrors = (tag: string, code: string) => [
  `${JSDELIVR}@${tag}/v1/currencies/${code}.min.json`,
  `https://${tag}.currency-api.pages.dev/v1/currencies/${code}.min.json`,
];

class NoSnapshot extends Error {}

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

export function setFxSource(next: FxSource): FxSource {
  const previous = source;
  source = next;
  return previous;
}

async function fetchWithTimeout(currency: Currency, date: string): Promise<number> {
  const signal = AbortSignal.timeout(FX_TIMEOUT_MS);
  const timedOut = new Promise<never>((_, reject) => {
    signal.addEventListener("abort", () => reject(signal.reason), { once: true });
  });
  return Promise.race([source(currency, date, signal), timedOut]);
}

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
  await db.batch([
    db
      .prepare("INSERT OR IGNORE INTO fx_rates (currency, date, rate, fetched_at) VALUES (?, ?, ?, ?)")
      .bind(currency, date, rate, new Date().toISOString()),
    db.prepare("DELETE FROM fx_failures WHERE currency = ? AND date = ?").bind(currency, date),
  ]);
  return (await cached()) ?? rate;
}
