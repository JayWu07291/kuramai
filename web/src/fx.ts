// 記帳頁的外幣估算（GLOSSARY「估算金額」）：規則和 Worker 一樣，估算的算法也共用。
import type { CategoryKind, PaymentAccount } from "./api";
import { estimate, HOME_CURRENCY } from "../../worker/src/currency";

/** 金額框和列表的金額：千分位，外幣最多兩位小數，不補 .00。 */
export const formatAmount = (n: number) => n.toLocaleString("en-US", { maximumFractionDigits: 2 });

/**
 * 金額框下面那行的估算：「≈ NT$38・估算」。rate 是 undefined 時匯率還在讀；
 * 是 null 時抓不到，說明存檔後會補算。
 */
export function estimateCaption(amount: number | null, rate: number | null | undefined): string {
  if (amount === null) return "";
  if (rate === undefined) return "≈ NT$…・估算";
  if (rate === null) return "估算金額存檔後補上";
  return `≈ NT$${formatAmount(estimate(amount, rate))}・估算`;
}

/**
 * 不能選外幣的原因；可以選時是 null。外幣只能是從台幣銀行帳戶刷卡或轉帳的支出，
 * 用外幣現金付的交易沒有估算金額（外幣現金帳戶在 #15 做）。
 */
export function currencyLock(kind: CategoryKind, account: PaymentAccount | undefined): string | null {
  if (kind === "income") return "收入只能記台幣";
  if (!account) return null;
  if (account.currency !== HOME_CURRENCY) return "外幣帳戶只能記帳戶的幣別";
  if (account.isCash) return "現金帳戶只能記台幣";
  return null;
}
