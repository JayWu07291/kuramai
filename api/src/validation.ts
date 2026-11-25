import type { CommitRequest, Target } from "./commit";
import { validationError } from "./errors";
import { type Check, type CommitRows, isInteger, isNonEmpty, type Table, TABLES, TRANSACTIONS } from "./tables";

const isUuid: Check = (v) =>
  typeof v === "string" && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(v);

const isObject = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);

const checksOf = (columns: Table["columns"]): Record<string, Check> => Object.fromEntries(Object.entries(columns).map(([name, c]) => [name, c.check]));

function parseRow<T>(value: unknown, fields: Record<string, Check>, where: string, retired: Record<string, Check> = {}): T {
  if (!isObject(value)) throw validationError(`${where} 要是物件`);
  for (const key of Object.keys(value)) {
    if (Object.hasOwn(retired, key)) {
      if (!retired[key](value[key])) throw validationError(`${where}.${key} 的型別不對`);
      continue;
    }
    if (!Object.hasOwn(fields, key)) throw validationError(`${where} 有不認得的欄位 ${key}`);
  }
  for (const [key, check] of Object.entries(fields)) {
    if (!(key in value)) throw validationError(`${where} 缺少 ${key}`);
    if (!check(value[key])) throw validationError(`${where}.${key} 的型別不對`);
  }
  return value as T;
}

function parseList<T>(value: unknown, fields: Record<string, Check>, where: string, retired?: Record<string, Check>): T[] {
  if (!Array.isArray(value)) throw validationError(`${where} 要是陣列`);
  return value.map((row, i) => parseRow<T>(row, fields, `${where}[${i}]`, retired));
}

function parseTable(t: Table, value: unknown): Record<string, unknown>[] {
  const where = `rows.${t.name}`;
  const list = parseList<Record<string, unknown>>(value ?? [], checksOf(t.columns), where, checksOf(t.retired ?? {}));
  const w = t.write;
  if (w.mode !== "upsert") return list;
  const seen = new Set<string>();
  list.forEach((row, i) => {
    const k = JSON.stringify(w.key.map((c) => row[c]));
    if (seen.has(k)) throw validationError(`${where}[${i}] 和前面的列重複`);
    seen.add(k);
  });
  return list;
}

const TARGET: Record<string, Check> = {
  txId: isNonEmpty,
  version: (v) => v === null || (isInteger(v) && (v as number) >= 1),
};

const COMMIT: Record<string, Check> = {
  commitId: isUuid,
  ledgerVersion: (v) => isInteger(v) && (v as number) >= 0,
  targets: Array.isArray,
  rows: isObject,
};

export function parseCommit(body: unknown): CommitRequest {
  const commit = parseRow<Record<string, unknown>>(body, COMMIT, "請求");
  const targets = parseList<Target>(commit.targets, TARGET, "targets");
  const given = commit.rows as Record<string, unknown>;
  const known = new Set<string>(TABLES.map((t) => t.name));
  for (const name of Object.keys(given)) {
    if (!known.has(name)) throw validationError(`rows 有不認得的資料表 ${name}`);
  }
  const transactions = parseList<CommitRows["transactions"][number]>(given.transactions ?? [], checksOf(TRANSACTIONS.columns), "rows.transactions");
  checkTargets(targets, transactions);
  const rows = Object.fromEntries(TABLES.map((t) => [t.name, t === TRANSACTIONS ? transactions : parseTable(t, given[t.name])])) as CommitRows;
  checkStrayRows(rows, new Set(transactions.map((t) => t.id)));
  return { commitId: commit.commitId as string, ledgerVersion: commit.ledgerVersion as number, targets, rows };
}

function checkTargets(targets: Target[], transactions: CommitRows["transactions"]) {
  const targetIds = new Set(targets.map((t) => t.txId));
  const rowIds = new Set(transactions.map((t) => t.id));
  if (targetIds.size !== targets.length || rowIds.size !== transactions.length) {
    throw validationError("targets 和 rows.transactions 的交易不能重複");
  }
  if ([...targetIds].some((id) => !rowIds.has(id))) throw validationError("targets 中的每筆目標交易都要有 rows.transactions 的交易列");
  const deletedCascade = transactions.find((t) => !targetIds.has(t.id) && t.deleted_at !== null);
  if (deletedCascade) throw validationError(`連帶交易 ${deletedCascade.id} 不能刪除：刪除要放進 targets`);
}

function checkStrayRows(rows: CommitRows, rowIds: Set<string>) {
  const stray = rows.postings.find((p) => !rowIds.has(p.tx_id));
  if (stray) throw validationError(`rows.postings 的 tx_id ${stray.tx_id} 不是這次送出的交易`);
  const strayAudit = rows.audit_log.find((a) => !rowIds.has(a.tx_id));
  if (strayAudit) throw validationError(`rows.audit_log 的 tx_id ${strayAudit.tx_id} 不是這次送出的交易`);
}
