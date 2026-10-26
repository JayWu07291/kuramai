// 首頁列表的金額和當天合計。Worker 的測試也拿它算一個月的列表合計，要等於月份彙總的「月收入 − 月支出」：
// 計入月支出、列表上卻算不到的金額（例如 #67 之前的現金盤點、#77 之前的匯兌損益）會讓那個測試失敗。
// 只依賴交易的型別，不碰畫面，Worker 的測試才 import 得到。

import type { Transaction } from "../../worker/src/transactions";

/**
 * 收入是正的、支出是負的；轉帳不是收入也不是支出，還沒估算出來的外幣交易也一樣，都算 0。
 * 現金盤點記的是支出，錢包比帳上多時差額是負的，這裡就變成正的。
 * 外幣換回台幣的兌換只算它的匯兌損益（照支出算），兌換本身的金額不算。
 */
export const signedAmount = (tx: Transaction) =>
  tx.kind === "income" ? (tx.amount ?? 0) : tx.kind === "transfer" ? -(tx.fxGainLoss?.amount ?? 0) : -(tx.amount ?? 0);

/** 當天合計：當天的收入減支出（含匯兌損益），不含轉帳的金額。 */
export const dayTotal = (txs: Transaction[]) => txs.reduce((sum, tx) => sum + signedAmount(tx), 0);

/** 兌換底下另外畫一列匯兌損益的：外幣換回台幣，而且有差額。 */
export const hasFxGainLoss = (tx: Transaction) => tx.kind === "transfer" && !!tx.fxGainLoss && tx.fxGainLoss.amount !== 0;
