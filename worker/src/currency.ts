/** 幣別（GLOSSARY「幣別」）。記帳頁和 Worker 共用這份清單。 */
export const HOME_CURRENCY = "TWD";

/** 記帳頁幣別清單的順序；第一個是台幣。 */
export const CURRENCIES = [
  { code: "TWD", name: "新台幣" },
  { code: "JPY", name: "日圓" },
  { code: "USD", name: "美元" },
  { code: "EUR", name: "歐元" },
  { code: "KRW", name: "韓元" },
  { code: "CNY", name: "人民幣" },
  { code: "HKD", name: "港幣" },
  { code: "GBP", name: "英鎊" },
  { code: "THB", name: "泰銖" },
  { code: "SGD", name: "新加坡幣" },
] as const;

export type Currency = (typeof CURRENCIES)[number]["code"];

export const isCurrency = (v: unknown): v is Currency => CURRENCIES.some((c) => c.code === v);

/**
 * 估算金額（GLOSSARY「估算金額」）：原幣金額乘上匯率，四捨五入成整數台幣。
 * 依絕對值進位再補回正負號，分錄的正負兩邊才會一樣大；先消掉浮點誤差，1624.5 才不會變成 1624.4999…。
 */
export function estimate(origAmount: number, rate: number): number {
  const exact = Math.round(Math.abs(origAmount) * rate * 1e6) / 1e6;
  return Math.sign(origAmount) * Math.round(exact);
}
