import { validationError } from "./errors";
import { fromDb, MONTH, POSTINGS, type RecordOf, selectColumns, TRANSACTIONS } from "./tables";

export const ledgerVersionQuery = (db: D1Database) => db.prepare("SELECT version FROM ledger WHERE id = 1");

export const ledgerVersionOf = (result: D1Result) => (result.results[0] as { version: number }).version;

export function parseMonth(month: string | undefined): string {
  if (!month || !MONTH.test(month)) throw validationError("month 要是 YYYY-MM");
  return month;
}

type TransactionRecord = Omit<RecordOf<typeof TRANSACTIONS>, "deleted_at"> & { deleted_at?: string | null };

function transactionsQuery(db: D1Database, where: string, param?: string, { deletedAt = false } = {}) {
  const columns = selectColumns(TRANSACTIONS, { alias: "t", omit: deletedAt ? [] : ["deleted_at"] });
  const params = param === undefined ? [] : [param];
  return [
    db.prepare(`SELECT ${columns} FROM transactions t WHERE ${where} ${TRANSACTIONS.readAll}`).bind(...params),
    db
      .prepare(`SELECT ${selectColumns(POSTINGS, { alias: "p" })} FROM postings p JOIN transactions t ON t.id = p.tx_id WHERE ${where} ORDER BY p.id`)
      .bind(...params),
  ];
}

export function withPostings(txs: D1Result, postings: D1Result) {
  const byTx = new Map<string, Omit<RecordOf<typeof POSTINGS>, "tx_id">[]>();
  for (const { tx_id, ...p } of fromDb(POSTINGS, postings.results as Record<string, unknown>[])) {
    const list = byTx.get(tx_id) ?? [];
    list.push(p);
    byTx.set(tx_id, list);
  }
  return (fromDb(TRANSACTIONS, txs.results as Record<string, unknown>[]) as TransactionRecord[]).map((t) => ({
    ...t,
    postings: byTx.get(t.id) ?? [],
  }));
}

const IN_MONTH = "t.deleted_at IS NULL AND t.date >= ?1 || '-01' AND t.date < ?1 || '-32'";

export async function listTransactionsOfMonth(db: D1Database, month: string) {
  const [ledger, txs, postings] = await db.batch<Record<string, unknown>>([
    ledgerVersionQuery(db),
    ...transactionsQuery(db, IN_MONTH, month),
  ]);
  return { ledgerVersion: ledgerVersionOf(ledger), transactions: withPostings(txs, postings) };
}

export function parseForeignCurrency(currency: string | undefined): string {
  if (!currency || !/^[A-Z]{3}$/.test(currency) || currency === "TWD") throw validationError("currency 要是外幣的幣別代碼，例如 JPY");
  return currency;
}

const ON_CURRENCY =
  "t.deleted_at IS NULL AND t.id IN (SELECT fp.tx_id FROM postings fp JOIN payment_accounts fa ON fa.id = fp.payment_account_id WHERE fa.currency = ?1)";

export async function listFxTransactions(db: D1Database, currency: string) {
  const [ledger, txs, postings] = await db.batch<Record<string, unknown>>([
    ledgerVersionQuery(db),
    ...transactionsQuery(db, ON_CURRENCY, currency),
  ]);
  return { ledgerVersion: ledgerVersionOf(ledger), transactions: withPostings(txs, postings) };
}

export function parseAccountId(account: string | undefined): string {
  if (!account) throw validationError("account 要是付款帳戶的 id");
  return account;
}

const ON_ACCOUNT = "t.deleted_at IS NULL AND t.id IN (SELECT ap.tx_id FROM postings ap WHERE ap.payment_account_id = ?1)";

export async function listAccountTransactions(db: D1Database, account: string) {
  const [ledger, txs, postings] = await db.batch<Record<string, unknown>>([
    ledgerVersionQuery(db),
    ...transactionsQuery(db, ON_ACCOUNT, account),
  ]);
  return { ledgerVersion: ledgerVersionOf(ledger), transactions: withPostings(txs, postings) };
}

const PENDING_FILL = "t.deleted_at IS NULL AND t.pending_fill = 1";

export async function listEstimateTransactions(db: D1Database) {
  const [ledger, txs, postings] = await db.batch<Record<string, unknown>>([
    ledgerVersionQuery(db),
    ...transactionsQuery(db, PENDING_FILL),
  ]);
  return { ledgerVersion: ledgerVersionOf(ledger), transactions: withPostings(txs, postings) };
}

export async function readTransactions(db: D1Database, ids: string[]) {
  const [ledger, txs, postings] = await db.batch<Record<string, unknown>>([
    ledgerVersionQuery(db),
    ...transactionsQuery(db, "t.id IN (SELECT value FROM json_each(?1))", JSON.stringify(ids), { deletedAt: true }),
  ]);
  const byId = new Map(withPostings(txs, postings).map((t) => [t.id, t]));
  return {
    ledgerVersion: ledgerVersionOf(ledger),
    transactions: ids.flatMap((id) => byId.get(id) ?? []),
  };
}

export function parseTransactionIds(ids: string[]): string[] {
  const unique = [...new Set(ids)];
  if (unique.length === 0 || unique.includes("")) throw validationError("id 要至少帶 1 個交易 id，例如 ?id=a&id=b");
  return unique;
}
