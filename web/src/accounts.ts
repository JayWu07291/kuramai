import { formatAmount, formatRate } from "./fx";

/**
 * 期初餘額輸入框的文字轉成整數：可以有千分位和負號（「-」或「−」），不能有小數。
 * 不是期初餘額時回傳 null。
 */
export function parseOpeningAmount(text: string): number | null {
  const m = /^([-−]?)(\d{1,3}(?:,\d{3})+|\d+)$/.exec(text.trim());
  if (!m) return null;
  const n = Number(m[2].replaceAll(",", ""));
  if (!Number.isSafeInteger(n)) return null;
  return m[1] && n !== 0 ? -n : n;
}

/** 帳戶頁的餘額：千分位、負號用「−」。台幣不寫幣別。 */
export const formatBalance = (n: number) => `${n < 0 ? "−" : ""}${formatAmount(Math.abs(n))}`;

/** 外幣帳戶的原幣金額：前面寫幣別代碼，外幣最多兩位小數。 */
export const formatForeign = (currency: string, n: number) => `${currency} ${formatBalance(n)}`;

/**
 * 外幣帳戶列的第二行：換匯成本（GLOSSARY「換匯成本」）。原幣餘額不是正的時沒有換匯成本；
 * 台幣成本寫在右邊原幣餘額的下面。
 */
export function foreignDetail(foreign: { amount: number; rate: number | null }, cost: number): string {
  if (foreign.rate !== null) return `換匯成本 ${formatRate(foreign.rate)}`;
  return foreign.amount === 0 && cost === 0 ? "還沒換匯" : "沒有換匯成本";
}

/**
 * 外幣帳戶的原幣金額（期初的原幣金額、錢包裡的外幣）：可以有千分位和最多兩位小數，不能是負數。
 * 不是金額時回傳 null。
 */
export function parseForeignAmount(text: string): number | null {
  const m = /^(\d{1,3}(?:,\d{3})+|\d+)(\.\d{1,2})?$/.exec(text.trim());
  if (!m) return null;
  const n = Number(m[1].replaceAll(",", "") + (m[2] ?? ""));
  return Number.isSafeInteger(Math.round(n * 100)) ? n : null;
}

/**
 * 現金盤點的實際金額：可以有千分位，不能是負數；台幣（decimals 0）不能有小數，外幣最多兩位小數。
 * 不是金額時回傳 null。
 */
export function parseCashAmount(text: string, decimals: 0 | 2 = 0): number | null {
  if (decimals === 2) return parseForeignAmount(text);
  return /^[-−]/.test(text.trim()) ? null : parseOpeningAmount(text);
}

/**
 * 現金盤點面板固定那一行的說明。difference 是帳上餘額 − 實際金額（台幣帳戶就是記成未記錄的現金支出的金額），
 * 還沒預覽時是 null。外幣現金帳戶的 difference 是原幣，記入的是依換匯成本換算的 homeDifference，
 * 換算不出來（抓不到市場匯率）時是 null。修改盤點（editing）時差額變成 0，記入會刪掉那筆盤點，要先說。
 */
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
