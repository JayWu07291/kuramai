import { formatAmount, formatRate } from "./fx";

export function parseOpeningAmount(text: string): number | null {
  const m = /^([-−]?)(\d{1,3}(?:,\d{3})+|\d+)$/.exec(text.trim());
  if (!m) return null;
  const n = Number(m[2].replaceAll(",", ""));
  if (!Number.isSafeInteger(n)) return null;
  return m[1] && n !== 0 ? -n : n;
}

export const formatBalance = (n: number) => `${n < 0 ? "−" : ""}${formatAmount(Math.abs(n))}`;

export const formatForeign = (currency: string, n: number) => `${currency} ${formatBalance(n)}`;

export function foreignDetail(foreign: { amount: number; rate: number | null }, cost: number): string {
  if (foreign.rate !== null) return `換匯成本 ${formatRate(foreign.rate)}`;
  return foreign.amount === 0 && cost === 0 ? "還沒換匯" : "沒有換匯成本";
}

export function parseForeignAmount(text: string): number | null {
  const m = /^(\d{1,3}(?:,\d{3})+|\d+)(\.\d{1,2})?$/.exec(text.trim());
  if (!m) return null;
  const n = Number(m[1].replaceAll(",", "") + (m[2] ?? ""));
  return Number.isSafeInteger(Math.round(n * 100)) ? n : null;
}

export function parseCashAmount(text: string, decimals: 0 | 2 = 0): number | null {
  if (decimals === 2) return parseForeignAmount(text);
  return /^[-−]/.test(text.trim()) ? null : parseOpeningAmount(text);
}

export function cashCountHint(
  difference: number | null,
  foreign?: { currency: string; homeDifference: number | null },
  editing = false,
): string {
  if (difference === null) return "輸入錢包裡的現金，先看差額再記入";
  if (difference === 0) return editing ? "錢包和帳上一樣，記入後刪除這筆盤點" : "錢包和帳上一樣，不用記入";
  const gap = `${formatAmount(Math.abs(difference))}${foreign ? ` ${foreign.currency}` : ""}`;
  const compared = `錢包比帳上${difference > 0 ? "少" : "多"} ${gap}`;
  const home = foreign ? foreign.homeDifference : difference;
  if (home === null) return `${compared}，台幣金額之後補上`;
  return `${compared}，記成 ${formatBalance(home)} 元的未記錄的現金支出`;
}
