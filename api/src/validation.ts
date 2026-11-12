import type { AuditRow, CommitRequest, MonthlySummaryRow, PostingRow, Target, TransactionRow } from "./commit";
import { validationError } from "./errors";
import type { CategoryRow, ItemPreferenceRow, MerchantRow, PaymentAccountRow, SubcategoryRow, TagRow } from "./settings";
import { MONTH } from "./transactions";

// 這裡只檢查格式：型別、必填、不認得的欄位。值合不合規則（交易種類、分錄加總為 0）由 Go 規則套件負責。
// 外鍵和 UNIQUE 由 D1 檢查，見 commit.ts 的 writeCommit。

type Check = (value: unknown) => boolean;

const isString: Check = (v) => typeof v === "string";
const isNonEmpty: Check = (v) => typeof v === "string" && v.length > 0;
const isInteger: Check = (v) => Number.isSafeInteger(v);
const isNumber: Check = (v) => typeof v === "number" && Number.isFinite(v);
const isBoolean: Check = (v) => typeof v === "boolean";
const isDate: Check = (v) => typeof v === "string" && /^\d{4}-\d{2}-\d{2}$/.test(v);
const isMonth: Check = (v) => typeof v === "string" && MONTH.test(v);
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
  merchant_id: nullable(isNonEmpty),
  note: nullable(isString),
  payment_method: nullable(isNonEmpty),
  created_at: isNonEmpty,
  updated_at: isNonEmpty,
  deleted_at: nullable(isNonEmpty),
  actual_amount: nullable(isInteger),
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

const PAYMENT_ACCOUNT: Record<string, Check> = {
  id: isNonEmpty,
  name: isNonEmpty,
  currency: isNonEmpty,
  is_cash: isBoolean,
  icon: nullable(isNonEmpty),
  sort_order: isInteger,
  archived: isBoolean,
};

const CATEGORY: Record<string, Check> = {
  id: isNonEmpty,
  kind: isNonEmpty,
  name: isNonEmpty,
  icon: nullable(isNonEmpty),
  color: nullable(isNonEmpty),
  sort_order: isInteger,
  archived: isBoolean,
};

const SUBCATEGORY: Record<string, Check> = {
  id: isNonEmpty,
  category_id: isNonEmpty,
  name: isNonEmpty,
  icon: nullable(isNonEmpty),
  color: nullable(isNonEmpty),
  sort_order: isInteger,
  is_system: isBoolean,
  archived: isBoolean,
};

const TAG: Record<string, Check> = { id: isNonEmpty, name: isNonEmpty, sort_order: isInteger };

const ITEM_PREFERENCE: Record<string, Check> = {
  subcategory_id: isNonEmpty,
  item: isNonEmpty,
  hidden: isBoolean,
  updated_at: isNonEmpty,
};

const MERCHANT: Record<string, Check> = {
  id: isNonEmpty,
  name: isNonEmpty,
  last_subcategory_id: nullable(isNonEmpty),
  last_payment_account_id: nullable(isNonEmpty),
  last_item: nullable(isNonEmpty),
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

/** rows 中每張資料表的欄位。新的資料表由後面的 ticket 加進來。 */
const TABLES = {
  transactions: TRANSACTION,
  postings: POSTING,
  audit_log: AUDIT,
  monthly_summary: MONTHLY_SUMMARY,
  payment_accounts: PAYMENT_ACCOUNT,
  categories: CATEGORY,
  subcategories: SUBCATEGORY,
  tags: TAG,
  item_preferences: ITEM_PREFERENCE,
  merchants: MERCHANT,
};

/** `POST /api/commit` 的格式檢查，格式見 `api-examples/commit-request.json`。 */
export function parseCommit(body: unknown): CommitRequest {
  const commit = parseRow<Record<string, unknown>>(body, COMMIT, "請求");
  const targets = parseList<Target>(commit.targets, TARGET, "targets");
  const rows = commit.rows as Record<string, unknown>;
  for (const table of Object.keys(rows)) {
    if (!Object.hasOwn(TABLES, table)) throw validationError(`rows 有不認得的資料表 ${table}`);
  }
  const transactions = parseList<TransactionRow>(rows.transactions ?? [], TRANSACTION, "rows.transactions");
  // 每筆目標交易（新增、修改或刪除）都有交易列。不在 targets 的交易列是連帶交易（ADR-0008）：
  // 只有換匯成本重算改了它的分錄，它已經存在、沒有刪除，版本不變。
  const targetIds = new Set(targets.map((t) => t.txId));
  const rowIds = new Set(transactions.map((t) => t.id));
  if (targetIds.size !== targets.length || rowIds.size !== transactions.length) {
    throw validationError("targets 和 rows.transactions 的交易不能重複");
  }
  if ([...targetIds].some((id) => !rowIds.has(id))) throw validationError("targets 中的每筆目標交易都要有 rows.transactions 的交易列");
  const deletedCascade = transactions.find((t) => !targetIds.has(t.id) && t.deleted_at !== null);
  if (deletedCascade) throw validationError(`連帶交易 ${deletedCascade.id} 不能刪除：刪除要放進 targets`);
  const postings = parseList<PostingRow>(rows.postings ?? [], POSTING, "rows.postings");
  // 分錄依 tx_id 整組取代，所以只能指向這次送出的交易：指向別的交易，等於不比對版本就改掉它。
  const stray = postings.find((p) => !rowIds.has(p.tx_id));
  if (stray) throw validationError(`rows.postings 的 tx_id ${stray.tx_id} 不是這次送出的交易`);
  // 稽核紀錄也只能寫給這次送出的交易：別的交易沒有比對版本，不該有新的變更列。
  const auditLog = parseList<AuditRow>(rows.audit_log ?? [], AUDIT, "rows.audit_log");
  const strayAudit = auditLog.find((a) => !rowIds.has(a.tx_id));
  if (strayAudit) throw validationError(`rows.audit_log 的 tx_id ${strayAudit.tx_id} 不是這次送出的交易`);
  const monthlySummary = parseMonthlySummary(rows.monthly_summary ?? []);
  // upsert 依序寫入，同一列送 2 次時結果由先後決定，所以擋下。
  const settings = {
    payment_accounts: parseUnique<PaymentAccountRow>(rows.payment_accounts, PAYMENT_ACCOUNT, "rows.payment_accounts", (a) => [a.id]),
    categories: parseUnique<CategoryRow>(rows.categories, CATEGORY, "rows.categories", (c) => [c.id]),
    subcategories: parseUnique<SubcategoryRow>(rows.subcategories, SUBCATEGORY, "rows.subcategories", (s) => [s.id]),
    tags: parseUnique<TagRow>(rows.tags, TAG, "rows.tags", (t) => [t.id]),
    item_preferences: parseUnique<ItemPreferenceRow>(rows.item_preferences, ITEM_PREFERENCE, "rows.item_preferences", (p) => [
      p.subcategory_id,
      p.item,
    ]),
    merchants: parseUnique<MerchantRow>(rows.merchants, MERCHANT, "rows.merchants", (m) => [m.id]),
  };
  return {
    commitId: commit.commitId as string,
    ledgerVersion: commit.ledgerVersion as number,
    targets,
    rows: { transactions, postings, audit_log: auditLog, monthly_summary: monthlySummary, ...settings },
  };
}

/** 依 fields 檢查一張資料表，key 相同的列不能出現 2 次。沒有這張資料表時是空的。 */
function parseUnique<T>(value: unknown, fields: Record<string, Check>, where: string, key: (row: T) => unknown[]): T[] {
  const list = parseList<T>(value ?? [], fields, where);
  const seen = new Set<string>();
  list.forEach((row, i) => {
    const k = JSON.stringify(key(row));
    if (seen.has(k)) throw validationError(`${where}[${i}] 和前面的列重複`);
    seen.add(k);
  });
  return list;
}

/**
 * 同一格不能送 2 次：覆寫是先刪再寫，2 列都會被接受，結果由先後決定。
 * 一格記在付款帳戶還是子類別，和分錄一樣由 Go 決定，這裡不檢查。
 */
const parseMonthlySummary = (value: unknown): MonthlySummaryRow[] =>
  parseUnique<MonthlySummaryRow>(value, MONTHLY_SUMMARY, "rows.monthly_summary", (s) => [s.month, s.payment_account_id, s.subcategory_id]);
