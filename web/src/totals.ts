// 首頁列表的金額和當天合計。Worker 的測試也拿它算一個月的列表合計，要等於月份彙總的「月收入 − 月支出」：
// 計入月支出、列表上卻算不到的金額（例如 #67 之前的現金盤點、#77 之前的匯兌損益）會讓那個測試失敗。
// 只依賴交易的型別，不碰畫面，Worker 的測試才 import 得到。

import type { Transaction } from "../../worker/src/transactions";

/**
 * 一筆交易計入月支出和月收入的金額，規則和伺服器的月份彙總一樣。收入計入月收入；支出和現金盤點計入月支出
 * （錢包比帳上多時差額是負的）。轉帳不是收入也不是支出，外幣換回台幣的兌換只把匯兌損益計入月支出。
 * 還沒估算出來的外幣交易算 0。
 */
export function monthContribution(tx: Transaction): { expense: number; income: number } {
  if (tx.kind === "income") return { expense: 0, income: tx.amount ?? 0 };
  if (tx.kind === "transfer") return { expense: tx.fxGainLoss?.amount ?? 0, income: 0 };
  return { expense: tx.amount ?? 0, income: 0 };
}

/** 列表上的金額：收入是正的、支出是負的，也就是這筆交易對結餘（月收入 − 月支出）的影響。 */
export const signedAmount = (tx: Transaction) => {
  const { expense, income } = monthContribution(tx);
  return income - expense;
};

/** 當天合計：當天的收入減支出（含匯兌損益），不含轉帳的金額。 */
export const dayTotal = (txs: Transaction[]) => txs.reduce((sum, tx) => sum + signedAmount(tx), 0);

/** 兌換底下另外畫一列匯兌損益的：外幣換回台幣，而且有差額。 */
export const hasFxGainLoss = (tx: Transaction) => tx.kind === "transfer" && !!tx.fxGainLoss && tx.fxGainLoss.amount !== 0;
