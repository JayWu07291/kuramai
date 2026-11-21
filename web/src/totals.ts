import type { Transaction } from "../../worker/src/transactions";

export function monthContribution(tx: Transaction): { expense: number; income: number } {
  if (tx.kind === "income") return { expense: 0, income: tx.amount ?? 0 };
  if (tx.kind === "transfer") return { expense: tx.fxGainLoss?.amount ?? 0, income: 0 };
  return { expense: tx.amount ?? 0, income: 0 };
}

export const signedAmount = (tx: Transaction) => {
  const { expense, income } = monthContribution(tx);
  return income - expense;
};

export const dayTotal = (txs: Transaction[]) => txs.reduce((sum, tx) => sum + signedAmount(tx), 0);

export const hasFxGainLoss = (tx: Transaction) => tx.kind === "transfer" && !!tx.fxGainLoss && tx.fxGainLoss.amount !== 0;
