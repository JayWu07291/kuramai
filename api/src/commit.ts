import { ApiError, validationError } from "./errors";

export type TransactionRow = {
  id: string;
  kind: string;
  date: string;
  item: string;
  note: string | null;
  payment_method: string | null;
  created_at: string;
  updated_at: string;
  deleted_at: string | null;
};

export type PostingRow = {
  tx_id: string;
  payment_account_id: string | null;
  subcategory_id: string | null;
  amount: number;
  orig_currency: string | null;
  orig_amount: number | null;
  fx_rate: number | null;
  is_estimate: boolean;
};

export type Target = { txId: string; version: number | null };

/** `POST /api/commit` 的請求，格式見 `api-examples/commit-request.json`。 */
export type CommitRequest = {
  commitId: string;
  ledgerVersion: number;
  targets: Target[];
  rows: { transactions: TransactionRow[]; postings: PostingRow[] };
};

export const readLedgerVersion = async (db: D1Database) =>
  (await db.prepare("SELECT version FROM ledger WHERE id = 1").first<number>("version")) ?? 0;

/**
 * 寫入一次送出，回傳新的帳本版本號。
 * 所有語句放在 1 個 batch：帳本版本號的比對在第一句，不一致時讓整個 batch 失敗，比對和寫入之間不會被別的送出插隊。
 */
export async function writeCommit(db: D1Database, commit: CommitRequest): Promise<number> {
  const { transactions, postings } = commit.rows;
  const replaced = [...new Set(postings.map((p) => p.tx_id))];
  const statements = [
    guardLedgerVersion(db, commit.ledgerVersion),
    ...transactions.map((t) => upsertTransaction(db, t)),
    // 分錄依交易整組取代：先刪掉這些交易的舊分錄，再寫入送來的。
    ...replaced.map((txId) => db.prepare("DELETE FROM postings WHERE tx_id = ?").bind(txId)),
    ...postings.map((p) => insertPosting(db, p)),
    db.prepare("UPDATE ledger SET version = version + 1 WHERE id = 1"),
  ];
  try {
    await db.batch(statements);
  } catch (err) {
    // batch 失敗時整批都沒有寫入。先看是不是帳本版本號在比對前被別的送出改了。
    const current = await readLedgerVersion(db);
    if (current !== commit.ledgerVersion) throw staleLedger(current);
    // 外鍵、UNIQUE、NOT NULL 不符是送來的資料有問題，不是伺服器的錯。
    if (err instanceof Error && err.message.includes("SQLITE_CONSTRAINT")) {
      throw validationError(`資料不符合資料表的限制：${err.message}`);
    }
    throw err;
  }
  return commit.ledgerVersion + 1;
}

/** 帳本版本號不一致：回 409 和目前的帳本版本號。目標交易的內容由 #157 加入。 */
export const staleLedger = (current: number) => new StaleLedgerError(current);

export class StaleLedgerError extends ApiError {
  constructor(readonly ledgerVersion: number) {
    super(409, "STALE_LEDGER", "帳本已被其他裝置更新，請重新讀取後再送出");
  }

  override toBody() {
    return { ...super.toBody(), ledgerVersion: this.ledgerVersion };
  }
}

/** 帳本版本號和 expected 不同時，json() 收到不是 JSON 的字串會丟出錯誤，整個 batch 跟著失敗。 */
const guardLedgerVersion = (db: D1Database, expected: number) =>
  db.prepare("SELECT CASE WHEN version = ?1 THEN 1 ELSE json('stale ledger') END FROM ledger WHERE id = 1").bind(expected);

// 交易的版本不在送來的列中：新增時用預設值 1，修改時不動（目標交易的版本加 1 由 #157 加入）。
const upsertTransaction = (db: D1Database, t: TransactionRow) =>
  db
    .prepare(
      `INSERT INTO transactions (id, kind, date, item, note, payment_method, created_at, updated_at, deleted_at)
       VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9)
       ON CONFLICT (id) DO UPDATE SET
         kind = excluded.kind, date = excluded.date, item = excluded.item, note = excluded.note,
         payment_method = excluded.payment_method, created_at = excluded.created_at,
         updated_at = excluded.updated_at, deleted_at = excluded.deleted_at`,
    )
    .bind(t.id, t.kind, t.date, t.item, t.note, t.payment_method, t.created_at, t.updated_at, t.deleted_at);

const insertPosting = (db: D1Database, p: PostingRow) =>
  db
    .prepare(
      `INSERT INTO postings (tx_id, payment_account_id, subcategory_id, amount, orig_currency, orig_amount, fx_rate, is_estimate)
       VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8)`,
    )
    .bind(p.tx_id, p.payment_account_id, p.subcategory_id, p.amount, p.orig_currency, p.orig_amount, p.fx_rate, p.is_estimate ? 1 : 0);
