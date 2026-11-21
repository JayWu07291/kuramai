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

export const allowedMethods = (isCash: boolean): PaymentMethod[] => (isCash ? ["cash"] : ["card", "transfer", "epay"]);

export const methodRule = (isCash: boolean) => (isCash ? "現金帳戶只能用現金付款" : "銀行帳戶只能刷卡、轉帳或電子支付");

export function fitMethod(isCash: boolean, method: PaymentMethod | null | undefined): PaymentMethod {
  const allowed = allowedMethods(isCash);
  return method && allowed.includes(method) ? method : allowed[0];
}
