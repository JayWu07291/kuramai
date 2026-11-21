import { CATEGORIES, fromDb, MERCHANTS, PAYMENT_ACCOUNTS, selectAll, SUBCATEGORIES, TAGS } from "./tables";
import { ledgerVersionOf, ledgerVersionQuery } from "./transactions";

export async function readWithVersion(db: D1Database, queries: D1PreparedStatement[]) {
  const [ledger, ...results] = await db.batch<Record<string, unknown>>([ledgerVersionQuery(db), ...queries]);
  return { ledgerVersion: ledgerVersionOf(ledger), results };
}

export async function listPaymentAccounts(db: D1Database) {
  const { ledgerVersion, results } = await readWithVersion(db, [selectAll(db, PAYMENT_ACCOUNTS)]);
  return { ledgerVersion, payment_accounts: fromDb(PAYMENT_ACCOUNTS, results[0].results) };
}

export async function listCategories(db: D1Database) {
  const { ledgerVersion, results } = await readWithVersion(db, [selectAll(db, CATEGORIES), selectAll(db, SUBCATEGORIES)]);
  return { ledgerVersion, categories: fromDb(CATEGORIES, results[0].results), subcategories: fromDb(SUBCATEGORIES, results[1].results) };
}

export async function listTags(db: D1Database) {
  const { ledgerVersion, results } = await readWithVersion(db, [selectAll(db, TAGS)]);
  return { ledgerVersion, tags: fromDb(TAGS, results[0].results) };
}

export async function listMerchants(db: D1Database) {
  const { ledgerVersion, results } = await readWithVersion(db, [selectAll(db, MERCHANTS)]);
  return { ledgerVersion, merchants: fromDb(MERCHANTS, results[0].results) };
}

type BalanceRow = { payment_account_id: string; currency: string; amount: number; orig_amount: number };

export async function listBalances(db: D1Database) {
  const { ledgerVersion, results } = await readWithVersion(db, [
    db.prepare(
      `SELECT a.id AS payment_account_id, a.currency, COALESCE(SUM(s.amount), 0) AS amount, COALESCE(SUM(s.orig_amount), 0) AS orig_amount
       FROM payment_accounts a
       LEFT JOIN monthly_summary s ON s.payment_account_id = a.id
       GROUP BY a.id
       ORDER BY a.sort_order, a.id`,
    ),
  ]);
  const balances = (results[0].results as BalanceRow[]).map(({ payment_account_id, currency, amount, orig_amount }) =>
    currency === "TWD" ? { payment_account_id, amount } : { payment_account_id, amount, orig_amount },
  );
  return { ledgerVersion, balances };
}
