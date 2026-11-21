export const HOME_CURRENCY = "TWD";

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

export function estimate(origAmount: number, rate: number): number {
  const exact = Math.round(Math.abs(origAmount) * rate * 1e6) / 1e6;
  return Math.sign(origAmount) * Math.round(exact);
}
