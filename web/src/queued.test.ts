import { describe, expect, it } from "vitest";
import type { MonthlySummary } from "../../worker/src/summary";
import type { NewTransaction, Transaction } from "../../worker/src/transactions";
import { previewOf, withQueued } from "./queued";

const tx = (id: string, date: string, kind: "expense" | "income", amount: number) =>
  ({ id, date, kind, amount }) as Transaction;
const summary = (expense: number, income: number): MonthlySummary => ({
  month: "2026-10",
  expense,
  income,
  balance: income - expense,
});

describe("withQueued", () => {
  it("把還在排隊的交易依交易日插進這個月的列表，並算進月支出、月收入和結餘", () => {
    const data = { summary: summary(100, 0), transactions: [tx("s2", "2026-10-20", "expense", 60), tx("s1", "2026-10-05", "expense", 40)] };
    const queued = [tx("p1", "2026-10-20", "expense", 87), tx("p2", "2026-10-10", "income", 500)];

    const merged = withQueued(data, queued);

    expect(merged.transactions.map((t) => t.id)).toEqual(["p1", "s2", "p2", "s1"]);
    expect(merged.summary).toEqual(summary(187, 500));
  });

  it("其他月份的、伺服器已經有的交易不重複算", () => {
    const data = { summary: summary(60, 0), transactions: [tx("a", "2026-10-20", "expense", 60)] };
    const queued = [tx("a", "2026-10-20", "expense", 60), tx("b", "2026-09-30", "expense", 10)];

    expect(withQueued(data, queued)).toEqual(data);
  });
});

describe("previewOf", () => {
  it("用記帳頁手上的分類、付款帳戶和標籤，組出伺服器回傳時的樣子", () => {
    const body: NewTransaction = {
      id: "a",
      kind: "expense",
      date: "2026-10-22",
      item: "午餐",
      note: null,
      categoryId: 2,
      amount: 123,
      paymentAccountId: 5,
      paymentMethod: "card",
      tagIds: [7],
      source: "mobile",
    };
    const category = { id: 2, name: "午餐", icon: "restaurant", color: "#c96" };
    const tags = [{ id: 7, name: "非必要" }, { id: 8, name: "旅行" }];

    const preview = previewOf(body, { category, account: { id: 5, name: "玉山" }, tags }, "2026-10-22T04:00:00.000Z");

    expect(preview).toEqual({
      id: "a",
      kind: "expense",
      date: "2026-10-22",
      item: "午餐",
      note: null,
      amount: 123,
      category,
      paymentAccount: { id: 5, name: "玉山" },
      paymentMethod: "card",
      tags: [{ id: 7, name: "非必要" }],
      // 新交易在伺服器上也是未對帳。
      status: "pending",
      source: "mobile",
      version: 0,
      createdAt: "2026-10-22T04:00:00.000Z",
      updatedAt: "2026-10-22T04:00:00.000Z",
    });
  });
});
