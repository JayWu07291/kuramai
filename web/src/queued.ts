import type { Category } from "../../worker/src/accounts";
import type { MonthlySummary } from "../../worker/src/summary";
import type { Tag } from "../../worker/src/tags";
import type { NewTransaction, Transaction } from "../../worker/src/transactions";

export type MonthData = { summary: MonthlySummary; transactions: Transaction[] };

/**
 * 首頁加上還在排隊、伺服器還沒有的交易：依交易日插進列表（同一天排在最前面），
 * 金額算進月支出、月收入和結餘。只算 summary 那個月份的交易。
 */
export function withQueued(data: MonthData, queued: Transaction[]): MonthData {
  const known = new Set(data.transactions.map((t) => t.id));
  const extra = queued.filter((t) => t.date.startsWith(`${data.summary.month}-`) && !known.has(t.id));
  if (extra.length === 0) return data;

  // 新的在前；sort 是穩定的，同一天時排隊中的（後排入的在前）放在伺服器回傳的前面。
  const transactions = [...extra.reverse(), ...data.transactions].sort((a, b) => b.date.localeCompare(a.date));
  const sum = (kind: Transaction["kind"]) => extra.filter((t) => t.kind === kind).reduce((s, t) => s + t.amount, 0);
  const expense = data.summary.expense + sum("expense");
  const income = data.summary.income + sum("income");
  return { transactions, summary: { ...data.summary, expense, income, balance: income - expense } };
}

/** 還在排隊的新交易，在伺服器回傳之前先顯示的樣子；新交易在伺服器上也是未對帳。 */
export function previewOf(
  body: NewTransaction,
  { category, account, tags }: { category: Category; account: { id: number; name: string }; tags: Tag[] },
  now: string,
): Transaction {
  return {
    id: body.id,
    kind: body.kind,
    date: body.date,
    item: body.item,
    note: body.note,
    amount: body.amount,
    category: { id: category.id, name: category.name, icon: category.icon, color: category.color },
    paymentAccount: { id: account.id, name: account.name },
    paymentMethod: body.paymentMethod,
    tags: tags.filter((t) => body.tagIds.includes(t.id)),
    status: "pending",
    source: body.source,
    version: 0,
    createdAt: now,
    updatedAt: now,
  };
}
