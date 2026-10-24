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
