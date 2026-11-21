import { type Currency, estimate, HOME_CURRENCY } from "../../worker/src/currency";

export const formatAmount = (n: number) => n.toLocaleString("en-US", { maximumFractionDigits: 2 });

export const formatRate = (rate: number) => rate.toLocaleString("en-US", { maximumFractionDigits: 4 });

export function estimateCaption(amount: number | null, rate: number | null | undefined): string {
  if (amount === null) return "";
  if (rate === undefined) return "≈ NT$…・估算";
  if (rate === null) return "估算金額存檔後補上";
  return `≈ NT$${formatAmount(estimate(amount, rate))}・估算`;
}

export type FxCostValue = { rate: number | null | undefined; isEstimate: boolean; homeAmount: number | null | undefined };

export function fxCostCaption(amount: number | null, value: FxCostValue): string {
  if (amount === null) return "";
  if (value.isEstimate) return estimateCaption(amount, value.rate);
  if (value.homeAmount === undefined) return "≈ NT$…・換匯成本";
  if (value.homeAmount === null) return "台幣金額存檔後算出";
  return `≈ NT$${formatAmount(value.homeAmount)}・換匯成本`;
}

export const fxGainLossCaption = (amount: number) =>
  `匯兌損益 ${amount > 0 ? "−" : amount < 0 ? "+" : ""}${formatAmount(Math.abs(amount))}`;

export function exchangeRateCaption(from: Currency, to: Currency, fromAmount: number | null, toAmount: number | null): string {
  if (fromAmount === null || toAmount === null) return "輸入付出和換到的金額，算出匯率";
  const [foreign, home, foreignAmount] = from === HOME_CURRENCY ? [to, fromAmount, toAmount] : [from, toAmount, fromAmount];
  return `1 ${foreign} = ${formatRate(home / foreignAmount)} ${HOME_CURRENCY}`;
}
