import { ApiError, validationError } from "./errors";
import { rebuildMonths } from "./monthly-summary";
import { type CommitRows, insertStatements, type CommitRowOf, TABLES, TRANSACTIONS, updateStatement, writeStatements } from "./tables";
import { ledgerVersionOf, ledgerVersionQuery, readTransactions } from "./transactions";

export type TransactionRow = CommitRowOf<typeof TRANSACTIONS>;

/** 目標交易。version 是 APP 讀取時的版本，null 表示新增。 */
export type Target = { txId: string; version: number | null };

/** `POST /api/commit` 的請求，格式見 `api-examples/commit-request.json`。rows 的每張資料表見 tables.ts 的描述。 */
export type CommitRequest = {
  commitId: string;
  ledgerVersion: number;
  targets: Target[];
  rows: CommitRows;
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
  // 在 batch 前用 1 個 batch 讀：送出編號、帳本版本號，和這次送出的交易在 D1 的交易日（送出前的交易日，決定要重算的月份）。
  // 送出編號只決定要不要寫入。讀完後才寫入的同一個編號由下面的 catch 處理：
  // commits 的主鍵（和帳本版本號的比對）讓後到的 batch 失敗，再讀一次就拿到先寫入的那一次的回應。
  const ids = commit.rows.transactions.map((t) => t.id);
  const [found, ledger, stored] = await db.batch<Record<string, unknown>>([
    findCommitQuery(db, commit.commitId, expiredBefore),
    ledgerVersionQuery(db),
    db.prepare("SELECT date FROM transactions WHERE id IN (SELECT value FROM json_each(?1))").bind(JSON.stringify(ids)),
  ]);
  const earlier = responseOf(found);
  if (earlier) return earlier;
  // 讀到的交易日只在帳本版本號等於 APP 讀到的版本號時用：batch 第一句再比對 1 次，版本號只會變大，
  // 2 次都相同表示這次讀取和寫入之間沒有別的送出，讀到的交易日就是送出前的交易日。
  if (ledgerVersionOf(ledger) !== commit.ledgerVersion) {
    throw new StaleLedgerError(await readTransactions(db, editedIds(commit)));
  }
  const beforeDates = (stored.results as { date: string }[]).map((r) => r.date);
  const response: CommitResponse = { ledgerVersion: commit.ledgerVersion + 1 };
  // 先刪過期的編號再寫入：過期的同一個編號還留著時，主鍵才不會擋下這次寫入。
  const record = [
    db.prepare("DELETE FROM commits WHERE created_at < ?1").bind(expiredBefore),
    db.prepare("INSERT INTO commits (id, response, created_at) VALUES (?1, ?2, ?3)").bind(commit.commitId, JSON.stringify(response), createdAt),
  ];
  try {
    await writeRows(db, commit, record, beforeDates);
  } catch (err) {
    // 同一個編號的另一個請求先寫入了（例如 APP 在回應前就重送）：回那一次的回應。
    const raced = await findCommit(db, commit.commitId, expiredBefore);
    if (raced) return raced;
    throw err;
  }
  return response;
}

/** 讀沒有過期的送出編號當時的回應的語句。 */
const findCommitQuery = (db: D1Database, commitId: string, expiredBefore: string) =>
  db.prepare("SELECT response FROM commits WHERE id = ?1 AND created_at >= ?2").bind(commitId, expiredBefore);

const responseOf = (result: D1Result) => {
  const row = result.results[0] as { response: string } | undefined;
  return row ? (JSON.parse(row.response) as CommitResponse) : null;
};

/** 沒有過期的送出編號當時的回應。 */
async function findCommit(db: D1Database, commitId: string, expiredBefore: string): Promise<CommitResponse | null> {
  return responseOf(await findCommitQuery(db, commitId, expiredBefore).all());
}

/** 修改或刪除的目標交易：targets 中 version 不是 null 的。 */
const editedTargets = (commit: CommitRequest) => commit.targets.filter((t): t is { txId: string; version: number } => t.version !== null);
const editedIds = (commit: CommitRequest) => editedTargets(commit).map((t) => t.txId);

/**
 * 寫入送出的列。record 是記住送出編號的語句，放在同一個 batch：送出失敗時編號也不留下。
 * beforeDates 是這次送出的交易在 D1 的交易日（送出前），和送出的交易列的交易日（送出後）一起決定要重算的月份。
 */
async function writeRows(db: D1Database, commit: CommitRequest, record: D1PreparedStatement[], beforeDates: string[]): Promise<void> {
  const { transactions } = commit.rows;
  // validation.ts 保證每筆目標交易都有交易列。不在 targets 的交易列是連帶交易。
  const versionOf = new Map(commit.targets.map((t) => [t.txId, t.version]));
  const edited = editedTargets(commit);
  const cascadedRows = transactions.filter((t) => !versionOf.has(t.id));
  const cascaded = cascadedRows.map((t) => t.id);
  const targetRows = transactions.filter((t) => versionOf.has(t.id));
  // 沒有刪除的交易列，分錄依交易整組取代，沒有送分錄時換成 0 筆（差額是 0 的現金盤點）。刪除不送分錄：分錄留在 D1。
  const liveIds = transactions.filter((t) => t.deleted_at === null).map((t) => t.id);
  const statements = [
    guardLedgerVersion(db, commit.ledgerVersion),
    ...edited.map((t) => guardTargetVersion(db, t.txId, t.version)),
    // 連帶交易：先確認它存在、沒有刪除。交易列只寫連帶交易可寫的欄位（輸入和待補算），其他欄位和版本不改。
    ...cascaded.map((txId) => guardCascaded(db, txId)),
    // 每張資料表依 TABLES 的順序（外鍵）和描述的寫入方式寫入：設定、交易、分錄（依交易整組取代）、稽核紀錄（只新增）。
    // 交易列用哪一個語句由這裡決定。
    ...TABLES.flatMap((t) =>
      t === TRANSACTIONS
        ? [
            ...insertTransactions(
              db,
              targetRows.filter((r) => versionOf.get(r.id) === null),
            ),
            ...targetRows.filter((r) => versionOf.get(r.id) !== null).map((r) => updateTarget(db, r)),
            ...cascadedRows.map((r) => updateCascaded(db, r)),
          ]
        : writeStatements(db, t, commit.rows[t.name], liveIds),
    ),
    // 分錄寫完後，整月重算受影響的月份：每筆交易送出前和送出後的交易日所在的月份。
    // 連帶交易不改交易日，它的交易日就是 D1 的交易日，已經在 beforeDates 中。
    ...rebuildMonths(db, [...beforeDates, ...targetRows.map((t) => t.date)]),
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
const insertTransactions = (db: D1Database, rows: TransactionRow[]) => insertStatements(db, TRANSACTIONS, rows);

/** 連帶交易不存在或已刪除時讓 batch 失敗。 */
const guardCascaded = (db: D1Database, txId: string) =>
  db.prepare(`SELECT CASE WHEN EXISTS (SELECT 1 FROM transactions WHERE id = ?1 AND deleted_at IS NULL) THEN 1 ELSE ${FAIL} END`).bind(txId);

// 修改或刪除的目標交易覆寫原本那列的每個欄位，版本加 1。刪除是軟刪除：deleted_at 有值，列留著。
// 連帶交易的版本不變（見 updateCascaded）。
const updateTarget = (db: D1Database, t: TransactionRow) => updateStatement(db, TRANSACTIONS, "id", t, { extraSet: "version = version + 1" });

/** 連帶交易只寫描述標成連帶交易可寫的欄位：輸入和待補算。其他欄位、版本和 updated_at 不變。 */
const updateCascaded = (db: D1Database, t: TransactionRow) => updateStatement(db, TRANSACTIONS, "id", t, { columns: TRANSACTIONS.cascade });
