// 外幣金額、匯率和記帳頁說明文字的排版：估算（GLOSSARY「估算金額」）、換匯成本（GLOSSARY「換匯成本」）、匯兌損益。
// 規則在記帳草稿（entry-draft.ts）和 entry-rules.ts。
import { type Currency, estimate, HOME_CURRENCY } from "../../worker/src/currency";

/** 金額框和列表的金額：千分位，外幣最多兩位小數，不補 .00。 */
export const formatAmount = (n: number) => n.toLocaleString("en-US", { maximumFractionDigits: 2 });

/** 匯率和換匯成本：最多四位小數，韓元這種一單位不到 0.1 台幣的才看得出差別。 */
export const formatRate = (rate: number) => rate.toLocaleString("en-US", { maximumFractionDigits: 4 });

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
 * 外幣帳戶付款用的匯率和台幣金額（正的）：undefined 時還在讀，null 時讀不到；isEstimate 是改用市場匯率。
 * 怎麼算由記帳草稿（entry-draft.ts）決定。
 */
export type FxCostValue = { rate: number | null | undefined; isEstimate: boolean; homeAmount: number | null | undefined };

/** 外幣帳戶付款時金額框下面那行：「≈ NT$2,504・換匯成本」；改用市場匯率時和刷卡一樣寫估算。 */
export function fxCostCaption(amount: number | null, value: FxCostValue): string {
  if (amount === null) return "";
  if (value.isEstimate) return estimateCaption(amount, value.rate);
  if (value.homeAmount === undefined) return "≈ NT$…・換匯成本";
  if (value.homeAmount === null) return "台幣金額存檔後算出";
  return `≈ NT$${formatAmount(value.homeAmount)}・換匯成本`;
}

/** 兌換時常用品項那一列的匯率：1 單位外幣換了多少台幣，台幣在付出或換到哪一邊都一樣。 */
/** 編輯外幣換回台幣的兌換時，匯率後面接的匯兌損益：和首頁那一列一樣照支出寫，換少了是「−」，換多了是「+」。 */
export const fxGainLossCaption = (amount: number) =>
  `匯兌損益 ${amount > 0 ? "−" : amount < 0 ? "+" : ""}${formatAmount(Math.abs(amount))}`;

export function exchangeRateCaption(from: Currency, to: Currency, fromAmount: number | null, toAmount: number | null): string {
  if (fromAmount === null || toAmount === null) return "輸入付出和換到的金額，算出匯率";
  const [foreign, home, foreignAmount] = from === HOME_CURRENCY ? [to, fromAmount, toAmount] : [from, toAmount, fromAmount];
  return `1 ${foreign} = ${formatRate(home / foreignAmount)} ${HOME_CURRENCY}`;
}
