import type { Source } from "./transaction-kinds";

export type AuditSnapshot = Record<string, string | number | number[] | null>;

export type AuditReason = "新增" | "修改" | "刪除" | "換匯成本重算";

export type AuditActor = Source | "system";
