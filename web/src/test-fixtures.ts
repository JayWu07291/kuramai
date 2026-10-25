// 測試用的交易：測試只寫它在意的欄位，其他用這裡的預設值。交易多了必填欄位時只改這裡。
import type { CategorizedTransaction, NewCategorized } from "../../worker/src/transactions";

/** 記帳頁送出的一筆台幣支出（POST /api/transactions 的內容）。 */
export function newExpense(overrides: Partial<NewCategorized> = {}): NewCategorized {
  return {
    id: "a",
    kind: "expense",
    date: "2026-10-22",
    item: "午餐",
    note: null,
    categoryId: 2,
    amount: 120,
    paymentAccountId: 5,
    paymentMethod: "card",
    tagIds: [],
    source: "mobile",
    currency: "TWD",
    homeAmount: null,
    ...overrides,
  };
}

/** 伺服器回傳的一筆台幣支出。 */
export function expenseTransaction(overrides: Partial<CategorizedTransaction> = {}): CategorizedTransaction {
  return {
    id: "8f0c7d4e-1b2a-4c3d-9e8f-0a1b2c3d4e5f",
    kind: "expense",
    date: "2026-10-18",
    item: "排骨便當",
    note: null,
    amount: 120,
    isEstimate: false,
    foreign: null,
    category: { id: 11, name: "午餐", icon: null, color: null },
    paymentAccount: { id: 2, name: "郵局" },
    paymentMethod: "card",
    homeAmount: null,
    tags: [],
    status: "pending",
    source: "web",
    version: 1,
    createdAt: "2026-10-18T04:00:00.000Z",
    updatedAt: "2026-10-18T04:00:00.000Z",
    ...overrides,
  };
}
