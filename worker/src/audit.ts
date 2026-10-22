import type { Source, TransactionFields } from "./transactions";

/** 稽核紀錄追蹤的欄位：使用者可以修改的欄位，付款帳戶是實際記上的那一個。 */
export type AuditSnapshot = TransactionFields & { paymentAccountId: number };

export type AuditReason = "新增" | "修改" | "刪除";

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
  actor: Source,
  at: string,
): D1PreparedStatement[] {
  const fields = Object.keys(after) as (keyof AuditSnapshot)[];
  return fields
    .map((field) => [field, before && JSON.stringify(before[field]), JSON.stringify(after[field])] as const)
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
  actor: Source,
  at: string,
): D1PreparedStatement {
  return db
    .prepare(
      `INSERT INTO audit_log (tx_id, field, old_value, new_value, reason, actor, created_at)
       VALUES (?, ?, ?, ?, ?, ?, ?)`,
    )
    .bind(txId, field, oldValue, newValue, reason, actor, at);
}
