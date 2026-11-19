import { validationError } from "./errors";
import { fromDb, MONTH, POSTINGS, type RecordOf, selectColumns, TRANSACTIONS } from "./tables";

/** 讀目前的帳本版本號。讀取端點把它放進自己的 batch，和列表一起讀。 */
export const ledgerVersionQuery = (db: D1Database) => db.prepare("SELECT version FROM ledger WHERE id = 1");

/** ledgerVersionQuery 的結果中的帳本版本號。 */
export const ledgerVersionOf = (result: D1Result) => (result.results[0] as { version: number }).version;

export function parseMonth(month: string | undefined): string {
  if (!month || !MONTH.test(month)) throw validationError("month 要是 YYYY-MM");
  return month;
}

/** 讀到的交易。列表不讀 deleted_at（列表只有沒有刪除的交易），export 和 409 讀。 */
type TransactionRecord = Omit<RecordOf<typeof TRANSACTIONS>, "deleted_at"> & { deleted_at?: string | null };

/**
 * 讀交易和它們的分錄的 2 個語句。where 是篩選交易的條件（別名 t），有 param 時 ?1 綁 param。
 * 呼叫的一方把語句放進自己的 batch，再用 withPostings 把分錄放進所屬的交易。
 */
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

/** 分錄放進所屬的交易，不再帶 tx_id。0／1 的欄位依描述轉回布林。 */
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
 * 同步套件把它放進記憶體帳本（rules.Ledger.WithCurrency），Go 規則套件從這個幣別的第一筆開始重算換匯成本（ADR-0007）。帳本版本號和列表在同一個 batch 讀。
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
 * 同步套件把它放進記憶體帳本（rules.Ledger.WithAccount），算現金盤點的帳上餘額。帳本版本號和列表在同一個 batch 讀。
 */
export async function listAccountTransactions(db: D1Database, account: string) {
  const [ledger, txs, postings] = await db.batch<Record<string, unknown>>([
    ledgerVersionQuery(db),
    ...transactionsQuery(db, ON_ACCOUNT, account),
  ]);
  return { ledgerVersion: ledgerVersionOf(ledger), transactions: withPostings(txs, postings) };
}

/** 待補算的交易：只照交易列的 pending_fill 篩選。這個值由 Go 規則套件寫入，Worker 不從分錄判斷。 */
const PENDING_FILL = "t.deleted_at IS NULL AND t.pending_fill = 1";

/**
 * 仍是估算金額的交易：沒有刪除、待補算的交易，每筆帶全部分錄，格式見 `api-examples/estimate-transactions-200.json`。
 * APP 取得匯率後用 Go 規則套件補算（rules.FillEstimate），再用一般的送出寫回。帳本版本號和列表在同一個 batch 讀。
 */
export async function listEstimateTransactions(db: D1Database) {
  const [ledger, txs, postings] = await db.batch<Record<string, unknown>>([
    ledgerVersionQuery(db),
    ...transactionsQuery(db, PENDING_FILL),
  ]);
  return { ledgerVersion: ledgerVersionOf(ledger), transactions: withPostings(txs, postings) };
}


/**
 * 帳本版本號和指定交易現在的內容（含軟刪除的交易，帶 deleted_at），依 ids 的順序。不存在的交易不在結果中。
 * 依 id 讀交易的端點（`api-examples/transactions-by-id-200.json`）和 409（`api-examples/commit-409.json`）都用它。
 * 同步套件用它讀修改、刪除和補算的目標交易：已刪除的交易帶 deleted_at，和「不存在」不同。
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

/** 依 id 讀交易的 id：至少 1 個，不能是空字串。重複的 id 只回 1 筆。 */
export function parseTransactionIds(ids: string[]): string[] {
  const unique = [...new Set(ids)];
  if (unique.length === 0 || unique.includes("")) throw validationError("id 要至少帶 1 個交易 id，例如 ?id=a&id=b");
  return unique;
}
