import { ApiError, validationError } from "./errors";
import { rebuildMonths } from "./monthly-summary";
import { type CommitRows, insertStatements, type CommitRowOf, TABLES, TRANSACTIONS, updateStatement, writeStatements } from "./tables";
import { ledgerVersionOf, ledgerVersionQuery, readTransactions } from "./transactions";

export type TransactionRow = CommitRowOf<typeof TRANSACTIONS>;

export type Target = { txId: string; version: number | null };

export type CommitRequest = {
  commitId: string;
  ledgerVersion: number;
  targets: Target[];
  rows: CommitRows;
};

export type CommitResponse = { ledgerVersion: number };

const COMMIT_ID_TTL_MS = 30 * 24 * 60 * 60 * 1000;

export async function writeCommit(db: D1Database, commit: CommitRequest): Promise<CommitResponse> {
  const now = Date.now();
  const createdAt = new Date(now).toISOString();
  const expiredBefore = new Date(now - COMMIT_ID_TTL_MS).toISOString();
  const ids = commit.rows.transactions.map((t) => t.id);
  const [found, ledger, stored] = await db.batch<Record<string, unknown>>([
    findCommitQuery(db, commit.commitId, expiredBefore),
    ledgerVersionQuery(db),
    db.prepare("SELECT date FROM transactions WHERE id IN (SELECT value FROM json_each(?1))").bind(JSON.stringify(ids)),
  ]);
  const earlier = responseOf(found);
  if (earlier) return earlier;
  if (ledgerVersionOf(ledger) !== commit.ledgerVersion) {
    throw new StaleLedgerError(await readTransactions(db, editedIds(commit)));
  }
  const beforeDates = (stored.results as { date: string }[]).map((r) => r.date);
  const response: CommitResponse = { ledgerVersion: commit.ledgerVersion + 1 };
  const record = [
    db.prepare("DELETE FROM commits WHERE created_at < ?1").bind(expiredBefore),
    db.prepare("INSERT INTO commits (id, response, created_at) VALUES (?1, ?2, ?3)").bind(commit.commitId, JSON.stringify(response), createdAt),
  ];
  try {
    await writeRows(db, commit, record, beforeDates);
  } catch (err) {
    const raced = await findCommit(db, commit.commitId, expiredBefore);
    if (raced) return raced;
    throw err;
  }
  return response;
}

const findCommitQuery = (db: D1Database, commitId: string, expiredBefore: string) =>
  db.prepare("SELECT response FROM commits WHERE id = ?1 AND created_at >= ?2").bind(commitId, expiredBefore);

const responseOf = (result: D1Result) => {
  const row = result.results[0] as { response: string } | undefined;
  return row ? (JSON.parse(row.response) as CommitResponse) : null;
};

async function findCommit(db: D1Database, commitId: string, expiredBefore: string): Promise<CommitResponse | null> {
  return responseOf(await findCommitQuery(db, commitId, expiredBefore).all());
}

const editedTargets = (commit: CommitRequest) => commit.targets.filter((t): t is { txId: string; version: number } => t.version !== null);
const editedIds = (commit: CommitRequest) => editedTargets(commit).map((t) => t.txId);

async function writeRows(db: D1Database, commit: CommitRequest, record: D1PreparedStatement[], beforeDates: string[]): Promise<void> {
  const { transactions } = commit.rows;
  const versionOf = new Map(commit.targets.map((t) => [t.txId, t.version]));
  const edited = editedTargets(commit);
  const cascadedRows = transactions.filter((t) => !versionOf.has(t.id));
  const cascaded = cascadedRows.map((t) => t.id);
  const targetRows = transactions.filter((t) => versionOf.has(t.id));
  const liveIds = transactions.filter((t) => t.deleted_at === null).map((t) => t.id);
  const statements = [
    guardLedgerVersion(db, commit.ledgerVersion),
    ...edited.map((t) => guardTargetVersion(db, t.txId, t.version)),
    ...cascaded.map((txId) => guardCascaded(db, txId)),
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
    ...rebuildMonths(db, [...beforeDates, ...targetRows.map((t) => t.date)]),
    ...record,
    db.prepare("UPDATE ledger SET version = version + 1 WHERE id = 1"),
  ];
  try {
    await db.batch(statements);
  } catch (err) {
    const current = await readTransactions(
      db,
      edited.map((t) => t.txId),
    );
    if (current.ledgerVersion !== commit.ledgerVersion) throw new StaleLedgerError(current);
    const found = new Map(current.transactions.map((t) => [t.id, t.version]));
    const wrong = edited.find((t) => found.get(t.txId) !== t.version);
    if (wrong) throw validationError(`targets 中交易 ${wrong.txId} 的 version 和 D1 不同，或交易不存在`);
    if (cascaded.length > 0) {
      const live = new Set((await readTransactions(db, cascaded)).transactions.filter((t) => !t.deleted_at).map((t) => t.id));
      const missing = cascaded.find((id) => !live.has(id));
      if (missing) throw validationError(`連帶交易 ${missing} 不存在或已刪除`);
    }
    if (err instanceof Error && err.message.includes("SQLITE_CONSTRAINT")) {
      throw validationError(`資料不符合資料表的限制：${err.message}`);
    }
    throw err;
  }
}

export class StaleLedgerError extends ApiError {
  constructor(readonly current: Awaited<ReturnType<typeof readTransactions>>) {
    super(409, "STALE_LEDGER", "帳本已被其他裝置更新，請重新讀取後再送出");
  }

  override toBody() {
    return { ...super.toBody(), ledgerVersion: this.current.ledgerVersion, transactions: this.current.transactions };
  }
}

const FAIL = "json('guard failed')";

const guardLedgerVersion = (db: D1Database, expected: number) =>
  db.prepare(`SELECT CASE WHEN version = ?1 THEN 1 ELSE ${FAIL} END FROM ledger WHERE id = 1`).bind(expected);

const guardTargetVersion = (db: D1Database, txId: string, expected: number) =>
  db.prepare(`SELECT CASE WHEN (SELECT version FROM transactions WHERE id = ?1) IS ?2 THEN 1 ELSE ${FAIL} END`).bind(txId, expected);

const insertTransactions = (db: D1Database, rows: TransactionRow[]) => insertStatements(db, TRANSACTIONS, rows);

const guardCascaded = (db: D1Database, txId: string) =>
  db.prepare(`SELECT CASE WHEN EXISTS (SELECT 1 FROM transactions WHERE id = ?1 AND deleted_at IS NULL) THEN 1 ELSE ${FAIL} END`).bind(txId);

const updateTarget = (db: D1Database, t: TransactionRow) => updateStatement(db, TRANSACTIONS, "id", t, { extraSet: "version = version + 1" });

const updateCascaded = (db: D1Database, t: TransactionRow) => updateStatement(db, TRANSACTIONS, "id", t, { columns: TRANSACTIONS.cascade });
