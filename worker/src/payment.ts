/** 付款方式：錢離開付款帳戶的途徑（GLOSSARY「付款方式」）。記帳頁和 Worker 共用這份規則。 */
export type PaymentMethod = "cash" | "card" | "transfer" | "epay";

export const PAYMENT_METHODS: PaymentMethod[] = ["cash", "card", "transfer", "epay"];

export const PAYMENT_METHOD_LABELS: Record<PaymentMethod, string> = {
  cash: "現金",
  card: "刷卡",
  transfer: "轉帳",
  epay: "電子支付",
};

export const isPaymentMethod = (v: unknown): v is PaymentMethod =>
  typeof v === "string" && (PAYMENT_METHODS as string[]).includes(v);

/** 現金帳戶只能用現金付款，銀行帳戶只能刷卡、轉帳或電子支付。 */
export const allowedMethods = (isCash: boolean): PaymentMethod[] => (isCash ? ["cash"] : ["card", "transfer", "epay"]);

/** 付款面板底下和 API 錯誤訊息裡說明的規則。 */
export const methodRule = (isCash: boolean) => (isCash ? "現金帳戶只能用現金付款" : "銀行帳戶只能刷卡、轉帳或電子支付");

/** 帳戶允許時沿用 method，否則改用帳戶允許的第一個。 */
export function fitMethod(isCash: boolean, method: PaymentMethod | null | undefined): PaymentMethod {
  const allowed = allowedMethods(isCash);
  return method && allowed.includes(method) ? method : allowed[0];
}
