import { expect } from "vitest";
import { api } from "./helpers";

/** 月彙總的一格，和 GET /api/monthly-summary 回應中的一列相同。 */
export type Cell = { payment_account_id: string | null; subcategory_id: string | null; amount: number; orig_amount: number | null };

type Posting = { payment_account_id: string | null; subcategory_id: string | null; amount: number; orig_currency: string | null; orig_amount: number | null };

const read = async (path: string) => {
  const res = await api(path);
  expect(res.status, path).toBe(200);
  return res.json() as Promise<any>;
};

const keyOf = (c: { payment_account_id: string | null; subcategory_id: string | null }) => `${c.payment_account_id ?? ""}|${c.subcategory_id ?? ""}`;

const sorted = (cells: Cell[]) => [...cells].sort((a, b) => keyOf(a).localeCompare(keyOf(b)));

/**
 * 從交易列表的分錄算出一個月份的月彙總：每一格是該月沒有刪除的交易記在這格的分錄的加總。
 * orig_amount 只有外幣帳戶的格有值：幣別和帳戶幣別相同的原幣金額加總。
 */
export async function summaryFromPostings(month: string): Promise<Cell[]> {
  const { payment_accounts } = await read("/payment-accounts");
  const currencyOf = new Map<string, string>(payment_accounts.map((a: { id: string; currency: string }) => [a.id, a.currency]));
  const { transactions } = await read(`/transactions?month=${month}`);
  const cells = new Map<string, Cell>();
  for (const p of transactions.flatMap((t: { postings: Posting[] }) => t.postings) as Posting[]) {
    const currency = p.payment_account_id ? currencyOf.get(p.payment_account_id) : undefined;
    const foreign = currency !== undefined && currency !== "TWD";
    const cell = cells.get(keyOf(p)) ?? {
      payment_account_id: p.payment_account_id,
      subcategory_id: p.subcategory_id,
      amount: 0,
      orig_amount: foreign ? 0 : null,
    };
    cell.amount += p.amount;
    if (foreign && p.orig_currency === currency) cell.orig_amount = (cell.orig_amount ?? 0) + (p.orig_amount ?? 0);
    cells.set(keyOf(p), cell);
  }
  return sorted([...cells.values()]);
}

/** 讀到的月彙總，依格排序。 */
export async function summaryOf(month: string): Promise<Cell[]> {
  return sorted((await read(`/monthly-summary?month=${month}`)).monthly_summary);
}

/** 每個月份的月彙總等於該月分錄的加總。 */
export async function expectSummaryIsSumOfPostings(...months: string[]) {
  for (const month of months) {
    expect(await summaryOf(month), month).toEqual(await summaryFromPostings(month));
  }
}
