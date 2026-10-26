import type { Source } from "./transaction-kinds";

/**
 * 稽核紀錄追蹤的欄位：使用者可以修改的欄位。支出和收入記實際記上的付款帳戶和付款方式，
 * 轉帳記轉出和轉入帳戶。
 */
export type AuditSnapshot = Record<string, string | number | number[] | null>;

export type AuditReason = "新增" | "修改" | "刪除" | "換匯成本重算";

/** 操作者：記帳的裝置；補算估算金額時順便重算換匯成本的是系統。 */
export type AuditActor = Source | "system";
