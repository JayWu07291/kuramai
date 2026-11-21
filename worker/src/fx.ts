import { type Currency, estimate, HOME_CURRENCY } from "./currency";
import { rateFor } from "./fx-rate";
import { fillEstimate, fillPendingFxCosts } from "./ledger-write";

export { currencyApi, FX_TIMEOUT_MS, type FxSource, rateFor, setFxSource } from "./fx-rate";

type PendingRow = { id: number; orig_currency: Currency; orig_amount: number; date: string };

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
    statements.push(...fillEstimate(db, p.id, estimate(p.orig_amount, rate), rate));
  }
  if (statements.length > 0) await db.batch(statements);
}
