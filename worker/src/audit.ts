import type { Source } from "./transaction-kinds";

/**
 * 稽核紀錄追蹤的欄位：使用者可以修改的欄位。支出和收入記實際記上的付款帳戶和付款方式，
 * 轉帳記轉出和轉入帳戶。
 */
export type AuditSnapshot = Record<string, string | number | number[] | null>;

export type AuditReason = "新增" | "修改" | "刪除" | "換匯成本重算";

/** 操作者：記帳的裝置；補算估算金額時順便重算換匯成本的是系統。 */
export type AuditActor = Source | "system";

/**
 * 寫入稽核紀錄的語句：before 和 after 不同的欄位各一列，新增時 before 是 null。
 * 要和寫入交易的語句放在同一個 D1 batch。
 */
export function auditChanges(
  db: D1Database,
  txId: string,
  before: AuditSnapshot | null,
  after: AuditSnapshot,
  reason: AuditReason,
  actor: AuditActor,
  at: string,
): D1PreparedStatement[] {
  // 只有一邊有的欄位（例如改成或改掉電子支付付外幣的實際台幣金額），另一邊當作 null。
  const fields = new Set([...Object.keys(before ?? {}), ...Object.keys(after)]);
  return [...fields]
    .map((field) => [field, before && JSON.stringify(before[field] ?? null), JSON.stringify(after[field] ?? null)] as const)
    .filter(([, oldValue, newValue]) => oldValue !== newValue)
    .map(([field, oldValue, newValue]) => auditRow(db, txId, field, oldValue, newValue, reason, actor, at));
}

export function auditRow(
  db: D1Database,
  txId: string,
  field: string,
  oldValue: string | null,
  newValue: string | null,
  reason: AuditReason,
  actor: AuditActor,
  at: string,
): D1PreparedStatement {
  return db
    .prepare(
      `INSERT INTO audit_log (tx_id, field, old_value, new_value, reason, actor, created_at)
       VALUES (?, ?, ?, ?, ?, ?, ?)`,
    )
    .bind(txId, field, oldValue, newValue, reason, actor, at);
}
