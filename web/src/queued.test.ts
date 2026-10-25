import { describe, expect, it } from "vitest";
import type { MonthlySummary } from "../../worker/src/summary";
import type { NewTransaction, Transaction } from "../../worker/src/transactions";
import { editedPreview, previewOf, withQueued } from "./queued";
import type { Change } from "./sync/sync";

const tx = (id: string, date: string, kind: Transaction["kind"], amount: number) =>
  ({ id, date, kind, amount }) as Transaction;
const summary = (expense: number, income: number): MonthlySummary => ({
  month: "2026-10",
  expense,
  income,
  balance: income - expense,
});

const created = (t: Transaction): Change => ({ type: "create", id: t.id, body: {} as NewTransaction, preview: t });
const updated = (t: Transaction): Change => ({
  type: "update",
  id: t.id,
  patch: { version: t.version - 1, source: "mobile" },
  preview: t,
});
const deleted = (id: string): Change => ({ type: "delete", id, version: 1, source: "mobile" });

describe("withQueued", () => {
  it("把還在排隊的新增依交易日插進這個月的列表，並算進月支出、月收入和結餘", () => {
    const data = { summary: summary(100, 0), transactions: [tx("s2", "2026-10-20", "expense", 60), tx("s1", "2026-10-05", "expense", 40)] };
    const queued = [created(tx("p1", "2026-10-20", "expense", 87)), created(tx("p2", "2026-10-10", "income", 500))];

    const merged = withQueued(data, queued);

    expect(merged.transactions.map((t) => t.id)).toEqual(["p1", "s2", "p2", "s1"]);
    expect(merged.summary).toEqual(summary(187, 500));
  });

  it("其他月份的、伺服器已經有的交易不重複算", () => {
    const data = { summary: summary(60, 0), transactions: [tx("a", "2026-10-20", "expense", 60)] };
    const queued = [created(tx("a", "2026-10-20", "expense", 60)), created(tx("b", "2026-09-30", "expense", 10))];

    expect(withQueued(data, queued)).toEqual(data);
  });

  it("排隊中的修改換掉伺服器的那筆，金額差額算進月結餘", () => {
    const data = { summary: summary(100, 0), transactions: [tx("a", "2026-10-20", "expense", 60), tx("b", "2026-10-05", "expense", 40)] };

    const merged = withQueued(data, [updated(tx("a", "2026-10-20", "expense", 90))]);

    expect(merged.transactions).toEqual([tx("a", "2026-10-20", "expense", 90), tx("b", "2026-10-05", "expense", 40)]);
    expect(merged.summary).toEqual(summary(130, 0));
  });

  it("改了交易日搬到別的月份時，從這個月拿掉；搬進來時加進這個月", () => {
    const october = { summary: summary(60, 0), transactions: [tx("a", "2026-10-20", "expense", 60)] };
    const moved = [updated(tx("a", "2026-09-30", "expense", 60)), updated(tx("b", "2026-10-01", "income", 5))];

    const merged = withQueued(october, moved);

    expect(merged.transactions.map((t) => t.id)).toEqual(["b"]);
    expect(merged.summary).toEqual(summary(0, 5));
  });

  it("排隊中的轉帳出現在列表，但不算進月支出和月收入", () => {
    const data = { summary: summary(60, 0), transactions: [tx("a", "2026-10-20", "expense", 60)] };

    const merged = withQueued(data, [created(tx("t", "2026-10-21", "transfer", 3000))]);

    expect(merged.transactions.map((t) => t.id)).toEqual(["t", "a"]);
    expect(merged.summary).toEqual(summary(60, 0));
  });

  it("排隊中的刪除先從列表和月結餘拿掉；同一筆改了又刪，以最後一次為準", () => {
    const data = { summary: summary(100, 0), transactions: [tx("a", "2026-10-20", "expense", 60), tx("b", "2026-10-05", "expense", 40)] };

    const merged = withQueued(data, [updated(tx("a", "2026-10-20", "expense", 90)), deleted("a")]);

    expect(merged.transactions.map((t) => t.id)).toEqual(["b"]);
    expect(merged.summary).toEqual(summary(40, 0));
  });
});

describe("withQueued 的估算金額", () => {
  it("還沒估算出來的外幣交易不算進月支出", () => {
    const data = { summary: summary(60, 0), transactions: [] };
    const pending = { ...tx("f", "2026-10-21", "expense", 0), amount: null } as unknown as Transaction;

    expect(withQueued(data, [created(pending)]).summary).toEqual(summary(60, 0));
  });
});

describe("editedPreview", () => {
  it("修改後的樣子沿用原本的狀態、來源和建立時間，version 是送出成功後的版本", () => {
    const original = { ...tx("a", "2026-10-20", "expense", 60), status: "cleared", source: "web", version: 3, createdAt: "c" } as Transaction;
    const edited = { ...tx("a", "2026-10-21", "expense", 90), status: "pending", source: "mobile", version: 0, createdAt: "n", updatedAt: "n" } as Transaction;

    expect(editedPreview(original, edited)).toEqual({ ...edited, status: "cleared", source: "web", version: 4, createdAt: "c" });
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
      currency: "TWD",
      homeAmount: null,
    };
    const category = { id: 2, name: "午餐", icon: "restaurant", color: "#c96" };
    const tags = [{ id: 7, name: "非必要" }, { id: 8, name: "旅行" }];

    const preview = previewOf(body, { category, accounts: [{ id: 5, name: "玉山" }], tags }, "2026-10-22T04:00:00.000Z");

    expect(preview).toEqual({
      id: "a",
      kind: "expense",
      date: "2026-10-22",
      item: "午餐",
      note: null,
      amount: 123,
      isEstimate: false,
      foreign: null,
      category,
      paymentAccount: { id: 5, name: "玉山" },
      paymentMethod: "card",
      homeAmount: null,
      tags: [{ id: 7, name: "非必要" }],
      // 新交易在伺服器上也是未對帳。
      status: "pending",
      source: "mobile",
      version: 0,
      createdAt: "2026-10-22T04:00:00.000Z",
      updatedAt: "2026-10-22T04:00:00.000Z",
    });
  });

  it("外幣支出用記帳頁抓到的匯率估算台幣金額", () => {
    const body: NewTransaction = {
      id: "f",
      kind: "expense",
      date: "2026-10-22",
      item: "拉麵",
      note: null,
      categoryId: 2,
      amount: 180,
      paymentAccountId: 5,
      paymentMethod: "card",
      tagIds: [],
      source: "mobile",
      currency: "JPY",
      homeAmount: null,
    };
    const context = { category: { id: 2, name: "午餐", icon: null, color: null }, accounts: [{ id: 5, name: "玉山" }], tags: [] };

    expect(previewOf(body, { ...context, rate: 0.2134 }, "n")).toMatchObject({
      amount: 38,
      isEstimate: true,
      foreign: { currency: "JPY", amount: 180, rate: 0.2134 },
    });
    // 還沒抓到匯率時和伺服器一樣，估算金額先留空。
    expect(previewOf(body, { ...context, rate: null }, "n")).toMatchObject({ amount: null, foreign: { rate: null } });
    // 外幣現金依換匯成本算的不是估算。
    expect(previewOf(body, { ...context, rate: 0.29, isEstimate: false }, "n")).toMatchObject({ amount: 52, isEstimate: false });
  });

  it("電子支付付外幣照實記台幣金額，不是估算", () => {
    const body: NewTransaction = {
      id: "e",
      kind: "expense",
      date: "2026-10-22",
      item: "拉麵",
      note: null,
      categoryId: 2,
      amount: 1000,
      paymentAccountId: 5,
      paymentMethod: "epay",
      tagIds: [],
      source: "mobile",
      currency: "JPY",
      homeAmount: 220,
    };
    const context = { category: { id: 2, name: "午餐", icon: null, color: null }, accounts: [{ id: 5, name: "玉山" }], tags: [] };

    expect(previewOf(body, { ...context, rate: 0.2134 }, "n")).toMatchObject({
      amount: 220,
      isEstimate: false,
      homeAmount: 220,
      foreign: { currency: "JPY", amount: 1000, rate: 0.22 },
    });
  });

  it("兌換的台幣金額是台幣那一邊的金額，並帶出兩邊的金額和匯率", () => {
    const body: NewTransaction = {
      id: "t",
      kind: "transfer",
      date: "2026-10-22",
      item: "",
      note: null,
      amount: 10000,
      toAmount: 2700,
      fromAccountId: 4,
      toAccountId: 2,
      tagIds: [],
      source: "mobile",
    };
    const accounts = [{ id: 2, name: "郵局", currency: "TWD" }, { id: 4, name: "現金（JPY）", currency: "JPY" }];

    expect(previewOf(body, { accounts, tags: [] }, "n")).toMatchObject({
      amount: 2700,
      exchange: { from: { currency: "JPY", amount: 10000 }, to: { currency: "TWD", amount: 2700 }, rate: 0.27 },
    });
  });

  it("同幣別外幣帳戶之間的轉帳，台幣金額依換匯成本換算，帶出原幣金額", () => {
    const body: NewTransaction = {
      id: "t",
      kind: "transfer",
      date: "2026-10-22",
      item: "",
      note: null,
      amount: 30000,
      toAmount: null,
      fromAccountId: 4,
      toAccountId: 6,
      tagIds: [],
      source: "mobile",
    };
    const accounts = [{ id: 4, name: "日圓活存", currency: "JPY" }, { id: 6, name: "現金（JPY）", currency: "JPY" }];

    expect(previewOf(body, { accounts, tags: [], rate: 0.29 }, "n")).toMatchObject({
      amount: 8700,
      exchange: null,
      foreign: { currency: "JPY", amount: 30000, rate: 0.29 },
    });
    // 還沒讀到換匯成本時台幣金額先記 0，和伺服器一樣。
    expect(previewOf(body, { accounts, tags: [] }, "n")).toMatchObject({ amount: 0, foreign: { rate: null } });
  });

  it("轉帳用轉出和轉入帳戶的名稱，沒有小類和付款方式", () => {
    const body: NewTransaction = {
      id: "t",
      kind: "transfer",
      date: "2026-10-22",
      item: "",
      note: null,
      amount: 3000,
      fromAccountId: 2,
      toAccountId: 1,
      toAmount: null,
      tagIds: [],
      source: "mobile",
    };
    const accounts = [{ id: 1, name: "現金" }, { id: 2, name: "郵局" }];

    const preview = previewOf(body, { accounts, tags: [] }, "2026-10-22T04:00:00.000Z");

    expect(preview).toEqual({
      id: "t",
      kind: "transfer",
      date: "2026-10-22",
      item: "",
      note: null,
      amount: 3000,
      fromAccount: { id: 2, name: "郵局" },
      toAccount: { id: 1, name: "現金" },
      exchange: null,
      foreign: null,
      tags: [],
      status: "pending",
      source: "mobile",
      version: 0,
      createdAt: "2026-10-22T04:00:00.000Z",
      updatedAt: "2026-10-22T04:00:00.000Z",
    });
  });
});
