import { ApiError } from "./errors";

export type Posting = { accountId: number; amount: number };

/** 支出：小類 +金額、付款帳戶 −金額。 */
export function expensePostings(categoryId: number, paymentAccountId: number, amount: number): Posting[] {
  return [
    { accountId: categoryId, amount },
    { accountId: paymentAccountId, amount: -amount },
  ];
}

/** 收入：付款帳戶 +金額、收入小類 −金額。 */
export function incomePostings(categoryId: number, paymentAccountId: number, amount: number): Posting[] {
  return [
    { accountId: paymentAccountId, amount },
    { accountId: categoryId, amount: -amount },
  ];
}

/** 轉帳：轉入帳戶 +金額、轉出帳戶 −金額。兩邊都是付款帳戶，不碰支出和收入小類。 */
export function transferPostings(fromAccountId: number, toAccountId: number, amount: number): Posting[] {
  return [
    { accountId: toAccountId, amount },
    { accountId: fromAccountId, amount: -amount },
  ];
}

/** 寫入前的最後一道檢查：同一筆交易的分錄加總必須為 0，金額必須是整數。 */
export function assertBalanced(postings: Posting[]): void {
  if (postings.some((p) => !Number.isSafeInteger(p.amount))) {
    throw new ApiError(422, "UNBALANCED_POSTINGS", "分錄金額必須是整數");
  }
  const sum = postings.reduce((acc, p) => acc + p.amount, 0);
  if (sum !== 0) throw new ApiError(422, "UNBALANCED_POSTINGS", `分錄加總為 ${sum}，不是 0`);
}
