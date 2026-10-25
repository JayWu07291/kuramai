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

/** 帳戶頁的餘額：千分位、負號用「−」。付款帳戶目前都是台幣，不寫幣別。 */
export const formatBalance = (n: number) => `${n < 0 ? "−" : ""}${Math.abs(n).toLocaleString()}`;

/** 現金盤點的實際金額：可以有千分位，不能是負數或小數。不是金額時回傳 null。 */
export function parseCashAmount(text: string): number | null {
  return /^[-−]/.test(text.trim()) ? null : parseOpeningAmount(text);
}

/**
 * 現金盤點面板固定那一行的說明。difference 是帳上餘額 − 實際金額（記成未記錄的現金支出的金額），
 * 還沒預覽時是 null。
 */
export function cashCountHint(difference: number | null): string {
  if (difference === null) return "輸入錢包裡的現金，先看差額再記入";
  if (difference === 0) return "錢包和帳上一樣，不用記入";
  const gap = Math.abs(difference).toLocaleString();
  return difference > 0
    ? `錢包比帳上少 ${gap}，記成 ${gap} 元的未記錄的現金支出`
    : `錢包比帳上多 ${gap}，記成 −${gap} 元的未記錄的現金支出`;
}
