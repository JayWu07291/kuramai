import { ApiError, validationError } from "./errors";
import { insertRows } from "./insert-rows";
import { type SettingsRows, upsertSettings } from "./settings";
import { readTransactions } from "./transactions";

export type TransactionRow = {
  id: string;
  kind: string;
  date: string;
  item: string;
  merchant_id: string | null;
  note: string | null;
  payment_method: string | null;
  created_at: string;
  updated_at: string;
  deleted_at: string | null;
  /** 現金盤點的實際金額，其他交易是 null。 */
  actual_amount: number | null;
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

/** 稽核紀錄的一列：一個欄位的舊值和新值（JSON 字串），由 Go 規則套件產生。 */
export type AuditRow = {
  tx_id: string;
  field: string;
  old_value: string | null;
  new_value: string | null;
  reason: string;
  actor: string;
  created_at: string;
};

/** 月彙總的一格（月份 × 付款帳戶或子類別）和它的新值，由 Go 規則套件算出。 */
export type MonthlySummaryRow = {
  month: string;
  payment_account_id: string | null;
  subcategory_id: string | null;
  amount: number;
};

/** 目標交易。version 是 APP 讀取時的版本，null 表示新增。 */
export type Target = { txId: string; version: number | null };

/** `POST /api/commit` 的請求，格式見 `api-examples/commit-request.json`。 */
export type CommitRequest = {
  commitId: string;
  ledgerVersion: number;
  targets: Target[];
  rows: {
    transactions: TransactionRow[];
    postings: PostingRow[];
    audit_log: AuditRow[];
    monthly_summary: MonthlySummaryRow[];
  } & SettingsRows;
};

/** `POST /api/commit` 成功時的回應，格式見 `api-examples/commit-200.json`。 */
export type CommitResponse = { ledgerVersion: number };

/** 送出編號保留的毫秒數（30 天）。過期的編號不再回當時的回應，它的列在之後的送出的 batch 裡刪除。 */
const COMMIT_ID_TTL_MS = 30 * 24 * 60 * 60 * 1000;

/**
 * 寫入一次送出，回傳回應。
 * 30 天內的送出編號已經記在 D1 時，回當時的回應，不寫入：回應在網路上遺失後，APP 用同一個編號重送。
 * 所有語句放在 1 個 batch：帳本版本號的比對在第一句，不一致時讓整個 batch 失敗，比對和寫入之間不會被別的送出插隊。
 */
export async function writeCommit(db: D1Database, commit: CommitRequest): Promise<CommitResponse> {
  const now = Date.now();
  const createdAt = new Date(now).toISOString();
  // created_at 早於 expiredBefore 的編號已經過期。
  const expiredBefore = new Date(now - COMMIT_ID_TTL_MS).toISOString();
  // 在 batch 前讀，只決定要不要寫入，不拿讀到的值寫入。讀完後才寫入的同一個編號由下面的 catch 處理：
  // commits 的主鍵（和帳本版本號的比對）讓後到的 batch 失敗，再讀一次就拿到先寫入的那一次的回應。
  const earlier = await findCommit(db, commit.commitId, expiredBefore);
  if (earlier) return earlier;
  const response: CommitResponse = { ledgerVersion: commit.ledgerVersion + 1 };
  // 先刪過期的編號再寫入：過期的同一個編號還留著時，主鍵才不會擋下這次寫入。
  const record = [
    db.prepare("DELETE FROM commits WHERE created_at < ?1").bind(expiredBefore),
    db.prepare("INSERT INTO commits (id, response, created_at) VALUES (?1, ?2, ?3)").bind(commit.commitId, JSON.stringify(response), createdAt),
  ];
  try {
    await writeRows(db, commit, record);
  } catch (err) {
    // 同一個編號的另一個請求先寫入了（例如 APP 在回應前就重送）：回那一次的回應。
    const raced = await findCommit(db, commit.commitId, expiredBefore);
    if (raced) return raced;
    throw err;
  }
  return response;
}

/** 沒有過期的送出編號當時的回應。 */
async function findCommit(db: D1Database, commitId: string, expiredBefore: string): Promise<CommitResponse | null> {
  const row = await db
    .prepare("SELECT response FROM commits WHERE id = ?1 AND created_at >= ?2")
    .bind(commitId, expiredBefore)
    .first<{ response: string }>();
  return row ? (JSON.parse(row.response) as CommitResponse) : null;
}

/** 寫入送出的列。record 是記住送出編號的語句，放在同一個 batch：送出失敗時編號也不留下。 */
async function writeRows(db: D1Database, commit: CommitRequest, record: D1PreparedStatement[]): Promise<void> {
  const { transactions, postings, audit_log, monthly_summary } = commit.rows;
  // validation.ts 保證每筆目標交易都有交易列。不在 targets 的交易列是連帶交易。
  const versionOf = new Map(commit.targets.map((t) => [t.txId, t.version]));
  const edited = commit.targets.filter((t): t is { txId: string; version: number } => t.version !== null);
  const cascaded = transactions.filter((t) => !versionOf.has(t.id)).map((t) => t.id);
  const targetRows = transactions.filter((t) => versionOf.has(t.id));
  const txIdsWithNewPostings = [...new Set(postings.map((p) => p.tx_id))];
  const statements = [
    guardLedgerVersion(db, commit.ledgerVersion),
    ...edited.map((t) => guardTargetVersion(db, t.txId, t.version)),
    // 連帶交易只換分錄：交易列的欄位和版本都不改，只確認它存在、沒有刪除。
    ...cascaded.map((txId) => guardCascaded(db, txId)),
    // 帳戶、分類、標籤、品項偏好、店家先寫：同一次送出的交易、分錄和月彙總可能用到新增的店家、付款帳戶或子類別（外鍵）。
    ...upsertSettings(db, commit.rows),
    ...insertTransactions(
      db,
      targetRows.filter((t) => versionOf.get(t.id) === null),
    ),
    ...targetRows.filter((t) => versionOf.get(t.id) !== null).map((t) => updateTarget(db, t)),
    // 分錄依交易整組取代：先刪掉這些交易的舊分錄，再寫入送來的。
    ...deletePostingsOf(db, txIdsWithNewPostings),
    ...insertPostings(db, postings),
    // 稽核紀錄只新增。
    ...insertAudit(db, audit_log),
    // 月彙總送來的是新值：每一格先刪掉舊的那列，再寫入新值。
    ...overwriteSummaryCells(db, monthly_summary),
    ...record,
    db.prepare("UPDATE ledger SET version = version + 1 WHERE id = 1"),
  ];
  try {
    await db.batch(statements);
  } catch (err) {
    // batch 失敗時整批都沒有寫入。先看是不是帳本版本號在比對前被別的送出改了。
    // 帳本版本號和目標交易在同一個 batch 讀，409 帶回的內容一定對應那個版本號。
    const current = await readTransactions(
      db,
      edited.map((t) => t.txId),
    );
    if (current.ledgerVersion !== commit.ledgerVersion) throw new StaleLedgerError(current);
    // 帳本版本號一致，目標交易的版本卻不同：APP 送了不是在這個帳本版本號讀到的版本，是請求的問題。
    const found = new Map(current.transactions.map((t) => [t.id, t.version]));
    const wrong = edited.find((t) => found.get(t.txId) !== t.version);
    if (wrong) throw validationError(`targets 中交易 ${wrong.txId} 的 version 和 D1 不同，或交易不存在`);
    // 帳本版本號一致，連帶交易卻不存在或已刪除：APP 不是依這個帳本版本號讀到的外幣交易算的。
    if (cascaded.length > 0) {
      const live = new Set((await readTransactions(db, cascaded)).transactions.filter((t) => !t.deleted_at).map((t) => t.id));
      const missing = cascaded.find((id) => !live.has(id));
      if (missing) throw validationError(`連帶交易 ${missing} 不存在或已刪除`);
    }
    // 外鍵、UNIQUE、NOT NULL 不符是送來的資料有問題，不是伺服器的錯。
    if (err instanceof Error && err.message.includes("SQLITE_CONSTRAINT")) {
      throw validationError(`資料不符合資料表的限制：${err.message}`);
    }
    throw err;
  }
}

/**
 * 帳本版本號不一致：回 409、目前的帳本版本號，和修改或刪除的目標交易現在的版本和完整內容（已刪除的 deleted_at 有值）。
 * 新增的目標交易不帶內容。格式見 `api-examples/commit-409.json`。
 */
export class StaleLedgerError extends ApiError {
  constructor(readonly current: Awaited<ReturnType<typeof readTransactions>>) {
    super(409, "STALE_LEDGER", "帳本已被其他裝置更新，請重新讀取後再送出");
  }

  override toBody() {
    return { ...super.toBody(), ledgerVersion: this.current.ledgerVersion, transactions: this.current.transactions };
  }
}

/** json() 收到不是 JSON 的字串會丟出錯誤，整個 batch 跟著失敗。比對不符時用它擋下。 */
const FAIL = "json('guard failed')";

/** 帳本版本號和 expected 不同時讓 batch 失敗。 */
const guardLedgerVersion = (db: D1Database, expected: number) =>
  db.prepare(`SELECT CASE WHEN version = ?1 THEN 1 ELSE ${FAIL} END FROM ledger WHERE id = 1`).bind(expected);

/** 目標交易現在的版本和 APP 讀到的不同（或交易不存在）時讓 batch 失敗。 */
const guardTargetVersion = (db: D1Database, txId: string, expected: number) =>
  db.prepare(`SELECT CASE WHEN (SELECT version FROM transactions WHERE id = ?1) IS ?2 THEN 1 ELSE ${FAIL} END`).bind(txId, expected);

// 新增的目標交易用一般的 INSERT，版本用預設值 1：id 已經存在時 UNIQUE 讓整個 batch 失敗，不會默默覆蓋別的交易。
const insertTransactions = (db: D1Database, rows: TransactionRow[]) =>
  insertRows(
    db,
    "INSERT INTO transactions (id, kind, date, item, note, payment_method, created_at, updated_at, deleted_at, merchant_id, actual_amount)",
    rows.map((t) => [t.id, t.kind, t.date, t.item, t.note, t.payment_method, t.created_at, t.updated_at, t.deleted_at, t.merchant_id, t.actual_amount]),
  );

/** 連帶交易不存在或已刪除時讓 batch 失敗。 */
const guardCascaded = (db: D1Database, txId: string) =>
  db.prepare(`SELECT CASE WHEN EXISTS (SELECT 1 FROM transactions WHERE id = ?1 AND deleted_at IS NULL) THEN 1 ELSE ${FAIL} END`).bind(txId);

// 修改或刪除的目標交易覆寫原本那列，版本加 1。刪除是軟刪除：deleted_at 有值，列留著。
// 連帶交易不寫交易列，版本不變（見 guardCascaded）。
const updateTarget = (db: D1Database, t: TransactionRow) =>
  db
    .prepare(
      `UPDATE transactions SET kind = ?2, date = ?3, item = ?4, note = ?5, payment_method = ?6,
         created_at = ?7, updated_at = ?8, deleted_at = ?9, merchant_id = ?10, actual_amount = ?11, version = version + 1
       WHERE id = ?1`,
    )
    .bind(t.id, t.kind, t.date, t.item, t.note, t.payment_method, t.created_at, t.updated_at, t.deleted_at, t.merchant_id, t.actual_amount);

/** 刪掉這些交易的全部分錄。ids 以 JSON 陣列綁成 1 個參數，不受每個語句 100 個參數的限制。 */
const deletePostingsOf = (db: D1Database, txIds: string[]) =>
  txIds.length === 0 ? [] : [db.prepare("DELETE FROM postings WHERE tx_id IN (SELECT value FROM json_each(?1))").bind(JSON.stringify(txIds))];

const insertPostings = (db: D1Database, rows: PostingRow[]) =>
  insertRows(
    db,
    "INSERT INTO postings (tx_id, payment_account_id, subcategory_id, amount, orig_currency, orig_amount, fx_rate, is_estimate)",
    rows.map((p) => [p.tx_id, p.payment_account_id, p.subcategory_id, p.amount, p.orig_currency, p.orig_amount, p.fx_rate, p.is_estimate ? 1 : 0]),
  );

/**
 * 把這些格子覆寫成送來的值：先刪掉每一格的舊列，再寫入新值。
 * 格子以 JSON 陣列綁成 1 個參數；`IS` 讓 NULL 的那一欄也比對得到。
 */
const overwriteSummaryCells = (db: D1Database, rows: MonthlySummaryRow[]) => {
  if (rows.length === 0) return [];
  const cells = rows.map((s) => [s.month, s.payment_account_id, s.subcategory_id]);
  return [
    db
      .prepare(
        // month IN (…) 讓 SQLite 用以 month 開頭的索引，只看送來的月份，不掃描整張資料表。
        `DELETE FROM monthly_summary WHERE month IN (SELECT value ->> 0 FROM json_each(?1)) AND EXISTS (
           SELECT 1 FROM json_each(?1) c
           WHERE c.value ->> 0 = month AND c.value ->> 1 IS payment_account_id AND c.value ->> 2 IS subcategory_id)`,
      )
      .bind(JSON.stringify(cells)),
    ...insertRows(
      db,
      "INSERT INTO monthly_summary (month, payment_account_id, subcategory_id, amount)",
      rows.map((s) => [s.month, s.payment_account_id, s.subcategory_id, s.amount]),
    ),
  ];
};

const insertAudit = (db: D1Database, rows: AuditRow[]) =>
  insertRows(
    db,
    "INSERT INTO audit_log (tx_id, field, old_value, new_value, reason, actor, created_at)",
    rows.map((a) => [a.tx_id, a.field, a.old_value, a.new_value, a.reason, a.actor, a.created_at]),
  );
