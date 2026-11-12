import { validationError } from "./errors";

/** 讀目前的帳本版本號。讀取端點把它放進自己的 batch，和列表一起讀。 */
export const ledgerVersionQuery = (db: D1Database) => db.prepare("SELECT version FROM ledger WHERE id = 1");

/** ledgerVersionQuery 的結果中的帳本版本號。 */
export const ledgerVersionOf = (result: D1Result) => (result.results[0] as { version: number }).version;

/** `YYYY-MM`，月份是 01～12。 */
export const MONTH = /^\d{4}-(0[1-9]|1[0-2])$/;

export function parseMonth(month: string | undefined): string {
  if (!month || !MONTH.test(month)) throw validationError("month 要是 YYYY-MM");
  return month;
}

type TransactionRecord = {
  id: string;
  kind: string;
  date: string;
  item: string;
  merchant_id: string | null;
  note: string | null;
  payment_method: string | null;
  version: number;
  created_at: string;
  updated_at: string;
  actual_amount: number | null;
  deleted_at?: string | null;
};

type PostingRecord = {
  tx_id: string;
  payment_account_id: string | null;
  subcategory_id: string | null;
  amount: number;
  orig_currency: string | null;
  orig_amount: number | null;
  fx_rate: number | null;
  is_estimate: number;
};

const TX_COLUMNS =
  "t.id, t.kind, t.date, t.item, t.merchant_id, t.note, t.payment_method, t.version, t.created_at, t.updated_at, t.actual_amount";
const POSTING_COLUMNS =
  "p.tx_id, p.payment_account_id, p.subcategory_id, p.amount, p.orig_currency, p.orig_amount, p.fx_rate, p.is_estimate";

/**
 * 讀交易和它們的分錄的 2 個語句。where 是篩選交易的條件（別名 t），有 param 時 ?1 綁 param。
 * 呼叫的一方把語句放進自己的 batch，再用 withPostings 把分錄放進所屬的交易。
 */
function transactionsQuery(db: D1Database, where: string, param?: string, { deletedAt = false } = {}) {
  const columns = deletedAt ? `${TX_COLUMNS}, t.deleted_at` : TX_COLUMNS;
  const params = param === undefined ? [] : [param];
  return [
    db.prepare(`SELECT ${columns} FROM transactions t WHERE ${where} ORDER BY t.date DESC, t.created_at DESC, t.id`).bind(...params),
    db
      .prepare(`SELECT ${POSTING_COLUMNS} FROM postings p JOIN transactions t ON t.id = p.tx_id WHERE ${where} ORDER BY p.id`)
      .bind(...params),
  ];
}

/** 分錄放進所屬的交易，不再帶 tx_id。D1 沒有布林，is_estimate 存成 0／1。 */
export function withPostings(txs: D1Result, postings: D1Result) {
  const byTx = new Map<string, (Omit<PostingRecord, "tx_id" | "is_estimate"> & { is_estimate: boolean })[]>();
  for (const { tx_id, is_estimate, ...p } of postings.results as PostingRecord[]) {
    const list = byTx.get(tx_id) ?? [];
    list.push({ ...p, is_estimate: is_estimate === 1 });
    byTx.set(tx_id, list);
  }
  return (txs.results as TransactionRecord[]).map((t) => ({ ...t, postings: byTx.get(t.id) ?? [] }));
}

const IN_MONTH = "t.deleted_at IS NULL AND t.date >= ?1 || '-01' AND t.date < ?1 || '-32'";

/**
 * 一個月份的交易列表（不含軟刪除的交易），每筆帶它的分錄，格式見 `api-examples/transactions-200.json`。
 * 帳本版本號和列表在同一個 batch 讀：batch 是同一個交易，讀到的版本號一定對應這份列表。
 */
export async function listTransactionsOfMonth(db: D1Database, month: string) {
  const [ledger, txs, postings] = await db.batch<Record<string, unknown>>([
    ledgerVersionQuery(db),
    ...transactionsQuery(db, IN_MONTH, month),
  ]);
  return { ledgerVersion: ledgerVersionOf(ledger), transactions: withPostings(txs, postings) };
}

/** 外幣的幣別：3 個大寫英文字母，不是台幣。 */
export function parseForeignCurrency(currency: string | undefined): string {
  if (!currency || !/^[A-Z]{3}$/.test(currency) || currency === "TWD") throw validationError("currency 要是外幣的幣別代碼，例如 JPY");
  return currency;
}

/** 有分錄記在這個幣別的付款帳戶上的交易。 */
const ON_CURRENCY =
  "t.deleted_at IS NULL AND t.id IN (SELECT fp.tx_id FROM postings fp JOIN payment_accounts fa ON fa.id = fp.payment_account_id WHERE fa.currency = ?1)";

/**
 * 一個幣別的外幣交易：記在這個幣別外幣帳戶上、沒有刪除的全部交易，每筆帶全部分錄，格式見 `api-examples/fx-transactions-200.json`。
 * Go 規則套件從這個幣別的第一筆開始重算換匯成本（ADR-0007）。帳本版本號和列表在同一個 batch 讀。
 */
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

/** 有分錄記在這個付款帳戶上的交易。 */
const ON_ACCOUNT = "t.deleted_at IS NULL AND t.id IN (SELECT ap.tx_id FROM postings ap WHERE ap.payment_account_id = ?1)";

/**
 * 一個付款帳戶的交易：記在這個帳戶上、沒有刪除的全部交易，每筆帶全部分錄，格式見 `api-examples/account-transactions-200.json`。
 * Go 規則套件用它算現金盤點的帳上餘額（rules.BookBalance）。帳本版本號和列表在同一個 batch 讀。
 */
export async function listAccountTransactions(db: D1Database, account: string) {
  const [ledger, txs, postings] = await db.batch<Record<string, unknown>>([
    ledgerVersionQuery(db),
    ...transactionsQuery(db, ON_ACCOUNT, account),
  ]);
  return { ledgerVersion: ledgerVersionOf(ledger), transactions: withPostings(txs, postings) };
}

/** 有還沒補算的估算分錄（標成估算、有原幣金額、匯率是 null）的交易。條件和 Go 的 StoredPosting.pending 相同。 */
const PENDING_ESTIMATE =
  "t.deleted_at IS NULL AND t.id IN (SELECT ep.tx_id FROM postings ep WHERE ep.is_estimate = 1 AND ep.fx_rate IS NULL AND ep.orig_currency IS NOT NULL AND ep.orig_amount IS NOT NULL)";

/**
 * 仍是估算金額的交易：沒有刪除、有還沒補算的估算分錄的交易，每筆帶全部分錄，格式見 `api-examples/estimate-transactions-200.json`。
 * APP 取得匯率後用 Go 規則套件補算（rules.FillEstimate），再用一般的送出寫回。帳本版本號和列表在同一個 batch 讀。
 */
export async function listEstimateTransactions(db: D1Database) {
  const [ledger, txs, postings] = await db.batch<Record<string, unknown>>([
    ledgerVersionQuery(db),
    ...transactionsQuery(db, PENDING_ESTIMATE),
  ]);
  return { ledgerVersion: ledgerVersionOf(ledger), transactions: withPostings(txs, postings) };
}

/**
 * 全部交易（含軟刪除的交易，帶 deleted_at）和全部分錄的 2 個語句，給 export 用。交易的順序和其他列表相同，分錄依 id。
 * 分錄不 JOIN 交易：每一列分錄只讀 1 次。呼叫的一方用 withPostings 把分錄放進所屬的交易。
 */
export const allTransactionsAndPostingsQueries = (db: D1Database) => [
  db.prepare(`SELECT ${TX_COLUMNS}, t.deleted_at FROM transactions t ORDER BY t.date DESC, t.created_at DESC, t.id`),
  db.prepare(`SELECT ${POSTING_COLUMNS} FROM postings p ORDER BY p.id`),
];

/**
 * 帳本版本號和指定交易現在的內容（含軟刪除的交易，帶 deleted_at），依 ids 的順序。不存在的交易不在結果中。
 * 409 用它帶回目標交易，格式見 `api-examples/commit-409.json`。
 */
export async function readTransactions(db: D1Database, ids: string[]) {
  const [ledger, txs, postings] = await db.batch<Record<string, unknown>>([
    ledgerVersionQuery(db),
    // ids 以 JSON 陣列綁成 1 個參數，不受 D1 每個語句 100 個參數的限制。
    ...transactionsQuery(db, "t.id IN (SELECT value FROM json_each(?1))", JSON.stringify(ids), { deletedAt: true }),
  ]);
  const byId = new Map(withPostings(txs, postings).map((t) => [t.id, t]));
  return {
    ledgerVersion: ledgerVersionOf(ledger),
    transactions: ids.flatMap((id) => byId.get(id) ?? []),
  };
}
