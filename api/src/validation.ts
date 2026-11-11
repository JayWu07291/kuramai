import type { AuditRow, CommitRequest, MonthlySummaryRow, PostingRow, Target, TransactionRow } from "./commit";
import { validationError } from "./errors";

// 這裡只檢查格式：型別、必填、不認得的欄位。值合不合規則（交易種類、分錄加總為 0）由 Go 規則套件負責。
// 外鍵和 UNIQUE 由 D1 檢查，見 commit.ts 的 writeCommit。

type Check = (value: unknown) => boolean;

const isString: Check = (v) => typeof v === "string";
const isNonEmpty: Check = (v) => typeof v === "string" && v.length > 0;
const isInteger: Check = (v) => Number.isSafeInteger(v);
const isNumber: Check = (v) => typeof v === "number" && Number.isFinite(v);
const isBoolean: Check = (v) => typeof v === "boolean";
const isDate: Check = (v) => typeof v === "string" && /^\d{4}-\d{2}-\d{2}$/.test(v);
const isMonth: Check = (v) => typeof v === "string" && /^\d{4}-(0[1-9]|1[0-2])$/.test(v);
const isUuid: Check = (v) =>
  typeof v === "string" && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(v);
const nullable =
  (check: Check): Check =>
  (v) =>
    v === null || check(v);

const isObject = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);

/** 依 fields 檢查一列：每個欄位都要有（可以是 null 的也要寫出 null），不能有 fields 以外的欄位。 */
function parseRow<T>(value: unknown, fields: Record<string, Check>, where: string): T {
  if (!isObject(value)) throw validationError(`${where} 要是物件`);
  for (const key of Object.keys(value)) {
    if (!Object.hasOwn(fields, key)) throw validationError(`${where} 有不認得的欄位 ${key}`);
  }
  for (const [key, check] of Object.entries(fields)) {
    if (!(key in value)) throw validationError(`${where} 缺少 ${key}`);
    if (!check(value[key])) throw validationError(`${where}.${key} 的型別不對`);
  }
  return value as T;
}

function parseList<T>(value: unknown, fields: Record<string, Check>, where: string): T[] {
  if (!Array.isArray(value)) throw validationError(`${where} 要是陣列`);
  return value.map((row, i) => parseRow<T>(row, fields, `${where}[${i}]`));
}

const TRANSACTION: Record<string, Check> = {
  id: isNonEmpty,
  kind: isNonEmpty,
  date: isDate,
  item: isString,
  note: nullable(isString),
  payment_method: nullable(isNonEmpty),
  created_at: isNonEmpty,
  updated_at: isNonEmpty,
  deleted_at: nullable(isNonEmpty),
};

const POSTING: Record<string, Check> = {
  tx_id: isNonEmpty,
  payment_account_id: nullable(isNonEmpty),
  subcategory_id: nullable(isNonEmpty),
  amount: isInteger,
  orig_currency: nullable(isNonEmpty),
  orig_amount: nullable(isInteger),
  fx_rate: nullable(isNumber),
  is_estimate: isBoolean,
};

const AUDIT: Record<string, Check> = {
  tx_id: isNonEmpty,
  field: isNonEmpty,
  old_value: nullable(isString),
  new_value: nullable(isString),
  reason: isNonEmpty,
  actor: isNonEmpty,
  created_at: isNonEmpty,
};

const MONTHLY_SUMMARY: Record<string, Check> = {
  month: isMonth,
  payment_account_id: nullable(isNonEmpty),
  subcategory_id: nullable(isNonEmpty),
  amount: isInteger,
};

const TARGET: Record<string, Check> = {
  txId: isNonEmpty,
  version: nullable((v) => isInteger(v) && (v as number) >= 1),
};

const COMMIT: Record<string, Check> = {
  commitId: isUuid,
  ledgerVersion: (v) => isInteger(v) && (v as number) >= 0,
  targets: Array.isArray,
  rows: isObject,
};

/** rows 中每張資料表的欄位。新的資料表（帳戶、月彙總等）由後面的 ticket 加進來。 */
const TABLES = { transactions: TRANSACTION, postings: POSTING, audit_log: AUDIT, monthly_summary: MONTHLY_SUMMARY };

/** `POST /api/commit` 的格式檢查，格式見 `api-examples/commit-request.json`。 */
export function parseCommit(body: unknown): CommitRequest {
  const commit = parseRow<Record<string, unknown>>(body, COMMIT, "請求");
  const targets = parseList<Target>(commit.targets, TARGET, "targets");
  const rows = commit.rows as Record<string, unknown>;
  for (const table of Object.keys(rows)) {
    if (!Object.hasOwn(TABLES, table)) throw validationError(`rows 有不認得的資料表 ${table}`);
  }
  const transactions = parseList<TransactionRow>(rows.transactions ?? [], TRANSACTION, "rows.transactions");
  // 目前每筆交易列都是目標交易（新增、修改或刪除），兩邊要一一對應。連帶交易（不是目標的交易列）由 #162 加入。
  const targetIds = new Set(targets.map((t) => t.txId));
  const rowIds = new Set(transactions.map((t) => t.id));
  if (targetIds.size !== targets.length || rowIds.size !== transactions.length) {
    throw validationError("targets 和 rows.transactions 的交易不能重複");
  }
  if (targetIds.size !== rowIds.size || [...rowIds].some((id) => !targetIds.has(id))) {
    throw validationError("rows.transactions 的每筆交易都要是 targets 中的目標交易，反之亦然");
  }
  const postings = parseList<PostingRow>(rows.postings ?? [], POSTING, "rows.postings");
  // 分錄依 tx_id 整組取代，所以只能指向這次送出的交易：指向別的交易，等於不比對版本就改掉它。
  const stray = postings.find((p) => !rowIds.has(p.tx_id));
  if (stray) throw validationError(`rows.postings 的 tx_id ${stray.tx_id} 不是這次送出的交易`);
  // 稽核紀錄也只能寫給這次送出的交易：別的交易沒有比對版本，不該有新的變更列。
  const auditLog = parseList<AuditRow>(rows.audit_log ?? [], AUDIT, "rows.audit_log");
  const strayAudit = auditLog.find((a) => !rowIds.has(a.tx_id));
  if (strayAudit) throw validationError(`rows.audit_log 的 tx_id ${strayAudit.tx_id} 不是這次送出的交易`);
  const monthlySummary = parseMonthlySummary(rows.monthly_summary ?? []);
  return {
    commitId: commit.commitId as string,
    ledgerVersion: commit.ledgerVersion as number,
    targets,
    rows: { transactions, postings, audit_log: auditLog, monthly_summary: monthlySummary },
  };
}

/** 月彙總的每一格要剛好記在付款帳戶或子類別其中一個上，同一格不能送 2 次（覆寫的先後會決定結果）。 */
function parseMonthlySummary(value: unknown): MonthlySummaryRow[] {
  const cells = parseList<MonthlySummaryRow>(value, MONTHLY_SUMMARY, "rows.monthly_summary");
  const seen = new Set<string>();
  cells.forEach((s, i) => {
    if ((s.payment_account_id === null) === (s.subcategory_id === null)) {
      throw validationError(`rows.monthly_summary[${i}] 的 payment_account_id 和 subcategory_id 要剛好一個有值`);
    }
    const key = JSON.stringify([s.month, s.payment_account_id, s.subcategory_id]);
    if (seen.has(key)) throw validationError(`rows.monthly_summary[${i}] 和前面的格重複`);
    seen.add(key);
  });
  return cells;
}
