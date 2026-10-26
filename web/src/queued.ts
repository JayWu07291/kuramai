import type { MonthlySummary } from "../../worker/src/summary";
import type { Transaction, TransferTransaction } from "../../worker/src/transactions";
import type { Change } from "./sync/sync";
import { monthContribution } from "./totals";

export type MonthData = { summary: MonthlySummary; transactions: Transaction[] };

/**
 * 首頁加上還在排隊、伺服器還沒收到的變更：新增和修改後的交易依交易日插進列表（同一天排在最前面），
 * 換掉伺服器回傳的同一筆；刪除的從列表拿掉。月支出、月收入和結餘跟著調整。只算 summary 那個月份的交易。
 */
export function withQueued(data: MonthData, queued: Change[]): MonthData {
  // 同一筆排了好幾次（改了又改、改了又刪）時以最後一次為準；null 是刪除。
  const latest = new Map<string, Transaction | null>();
  for (const c of queued) {
    if (c.type === "delete") latest.set(c.id, null);
    else if (c.preview) latest.set(c.id, c.preview);
  }
  if (latest.size === 0) return data;

  const inMonth = (t: Transaction) => t.date.startsWith(`${data.summary.month}-`);
  const replaced = data.transactions.filter((t) => latest.has(t.id));
  const kept = data.transactions.filter((t) => !latest.has(t.id));
  const extra = [...latest.values()].filter((t): t is Transaction => t !== null && inMonth(t));

  // 新的在前；sort 是穩定的，同一天時排隊中的（後排入的在前）放在伺服器回傳的前面。
  const transactions = [...extra.reverse(), ...kept].sort((a, b) => b.date.localeCompare(a.date));
  // 計入月支出、月收入的規則和首頁列表共用（totals.ts），列表合計才會等於結餘。
  const sum = (txs: Transaction[], field: "expense" | "income") =>
    txs.reduce((s, t) => s + monthContribution(t)[field], 0);
  const expense = data.summary.expense - sum(replaced, "expense") + sum(extra, "expense");
  const income = data.summary.income - sum(replaced, "income") + sum(extra, "income");
  return { transactions, summary: { ...data.summary, expense, income, balance: income - expense } };
}

/**
 * 修改後、伺服器回傳之前先顯示的樣子：狀態、來源和建立時間不變，version 是送出成功後的版本。
 * 兌換的帳戶和兩邊金額都沒改時沿用原本的匯兌損益；改了的話用戶端算不出來，先當作 0，同步後換成伺服器算的。
 */
export function editedPreview(original: Transaction, edited: Transaction): Transaction {
  const preview = {
    ...edited,
    status: original.status,
    source: original.source,
    version: original.version + 1,
    createdAt: original.createdAt,
  };
  if (preview.kind === "transfer" && original.kind === "transfer" && sameExchange(original, preview)) {
    return { ...preview, fxGainLoss: original.fxGainLoss };
  }
  return preview;
}

const sameExchange = (a: TransferTransaction, b: TransferTransaction) =>
  a.exchange !== null &&
  b.exchange !== null &&
  a.fromAccount.id === b.fromAccount.id &&
  a.toAccount.id === b.toAccount.id &&
  a.exchange.from.amount === b.exchange.from.amount &&
  a.exchange.to.amount === b.exchange.to.amount;
