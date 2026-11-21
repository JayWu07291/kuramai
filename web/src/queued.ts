import type { MonthlySummary } from "../../worker/src/summary";
import type { Transaction, TransferTransaction } from "../../worker/src/transactions";
import type { Change } from "./sync/sync";
import { monthContribution } from "./totals";

export type MonthData = { summary: MonthlySummary; transactions: Transaction[] };

export function withQueued(data: MonthData, queued: Change[]): MonthData {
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

  const transactions = [...extra.reverse(), ...kept].sort((a, b) => b.date.localeCompare(a.date));
  const sum = (txs: Transaction[], field: "expense" | "income") =>
    txs.reduce((s, t) => s + monthContribution(t)[field], 0);
  const expense = data.summary.expense - sum(replaced, "expense") + sum(extra, "expense");
  const income = data.summary.income - sum(replaced, "income") + sum(extra, "income");
  return { transactions, summary: { ...data.summary, expense, income, balance: income - expense } };
}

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
