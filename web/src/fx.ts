// 記帳頁的外幣估算（GLOSSARY「估算金額」）和換匯成本（GLOSSARY「換匯成本」）：規則和 Worker 一樣，算法也共用。
import type { CategoryKind, PaymentAccount } from "./api";
import { type Currency, estimate, HOME_CURRENCY } from "../../worker/src/currency";
import { type FxState, valueAtCost } from "../../worker/src/fx-cost";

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

/** 幣別不能自由選：只能是 currency。fixed 是外幣帳戶，幣別固定成帳戶的幣別（按鈕畫虛線）。 */
export type CurrencyLock = { currency: Currency; reason: string; fixed: boolean };

/**
 * 幣別的規則；可以自由選時是 null。外幣只能記在台幣銀行帳戶上（刷卡、轉帳和收入是估算金額，電子支付照實記），
 * 或記在外幣帳戶上（幣別固定是帳戶的幣別，依換匯成本計算）；台幣現金帳戶只能記台幣。原因依付款或存入帳戶寫。
 */
export function currencyLock(kind: CategoryKind, account: PaymentAccount | undefined): CurrencyLock | null {
  if (!account) return null;
  if (account.currency !== HOME_CURRENCY) {
    const currency = account.currency as Currency;
    const role = kind === "income" ? "存入帳戶" : "付款帳戶";
    return { currency, reason: `${role}是${account.name}，幣別固定為 ${currency}`, fixed: true };
  }
  if (account.isCash) {
    const reason = kind === "income" ? `存入帳戶是${account.name}，只能記台幣` : "現金帳戶只能記台幣";
    return { currency: HOME_CURRENCY, reason, fixed: false };
  }
  return null;
}

/**
 * 外幣帳戶付款用的匯率和台幣金額（正的）：undefined 時還在讀，null 時讀不到；isEstimate 是改用市場匯率。
 */
export type FxCostValue = { rate: number | null | undefined; isEstimate: boolean; homeAmount: number | null | undefined };

/**
 * 外幣帳戶付款的匯率和台幣金額，和伺服器重算用同一條規則（fx-cost.ts 的 valueAtCost）：交易日之前的原幣餘額
 * 夠付時用換匯成本，剛好用完時是剩下的台幣成本，不夠或還沒換匯時改用市場匯率估算。cost 是 undefined 時
 * 換匯成本還在讀，null 時讀不到（離線）。inflow 是錢流入外幣帳戶（收入、同幣別外幣帳戶之間的轉帳）：有換匯成本就用。
 */
export function fxCostValue(
  amount: number,
  cost: FxState | null | undefined,
  market: number | null | undefined,
  inflow = false,
): FxCostValue {
  if (cost === undefined) return { rate: undefined, isEstimate: false, homeAmount: undefined };
  if (cost === null) return { rate: null, isEstimate: false, homeAmount: null };
  const atCost = valueAtCost(inflow ? amount : -amount, cost);
  if (atCost) return { rate: atCost.rate, isEstimate: false, homeAmount: Math.abs(atCost.amount) };
  return { rate: market, isEstimate: true, homeAmount: market == null ? market : estimate(amount, market) };
}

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
