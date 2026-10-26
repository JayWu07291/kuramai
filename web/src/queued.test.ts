import { describe, expect, it } from "vitest";
import type { MonthlySummary } from "../../worker/src/summary";
import type { NewTransaction, Transaction, TransferTransaction } from "../../worker/src/transactions";
import { editedPreview, withQueued } from "./queued";
import { dayTotal } from "./totals";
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

/** 10,000 JPY 換回 2,700 TWD，換匯成本是 2,900，匯兌損益 +200 計入月支出。 */
const exchangeBack = (id: string, overrides: Partial<TransferTransaction> = {}) =>
  ({
    id,
    kind: "transfer",
    date: "2026-10-20",
    item: "換回台幣",
    amount: 2700,
    fromAccount: { id: 4, name: "現金（JPY）" },
    toAccount: { id: 2, name: "郵局" },
    exchange: { from: { currency: "JPY", amount: 10000 }, to: { currency: "TWD", amount: 2700 }, rate: 0.27 },
    foreign: null,
    fxGainLoss: { amount: 200, category: { id: 9, name: "匯兌損益", icon: null, color: null } },
    version: 1,
    ...overrides,
  }) as TransferTransaction;

describe("withQueued 的匯兌損益", () => {
  it("排隊刪除換回台幣的兌換，月支出扣掉它的匯兌損益", () => {
    const data = { summary: summary(260, 0), transactions: [exchangeBack("x"), tx("a", "2026-10-05", "expense", 60)] };

    const merged = withQueued(data, [deleted("x")]);

    expect(merged.transactions.map((t) => t.id)).toEqual(["a"]);
    expect(merged.summary).toEqual(summary(60, 0));
  });

  it("排隊修改兌換只改品項，預覽保留匯兌損益，月支出不變", () => {
    const original = exchangeBack("x");
    const preview = editedPreview(original, { ...original, item: "機場換錢", fxGainLoss: null, version: 0 });
    const data = { summary: summary(200, 0), transactions: [original] };

    const merged = withQueued(data, [updated(preview)]);

    expect(preview.kind === "transfer" && preview.fxGainLoss).toEqual(original.fxGainLoss);
    expect(merged.summary).toEqual(summary(200, 0));
  });

  it("兌換改了金額時，用戶端算不出新的匯兌損益，先當作 0", () => {
    const original = exchangeBack("x");
    const exchange = { ...original.exchange!, to: { currency: "TWD" as const, amount: 2800 } };
    const preview = editedPreview(original, { ...original, amount: 2800, exchange, fxGainLoss: null, version: 0 });

    expect(preview.kind === "transfer" && preview.fxGainLoss).toBeNull();
  });

  it("混合排隊的新增、修改、刪除之後，列表的合計仍等於月收入 − 月支出", () => {
    const transactions = [
      exchangeBack("x"),
      exchangeBack("y", { date: "2026-10-12", fxGainLoss: { amount: -50, category: { id: 9, name: "匯兌損益", icon: null, color: null } } }),
      tx("a", "2026-10-10", "expense", 60),
      tx("i", "2026-10-03", "income", 1000),
    ];
    const data = { summary: summary(210, 1000), transactions };
    expect(dayTotal(data.transactions)).toBe(data.summary.balance);

    const y = transactions[1] as TransferTransaction;
    const merged = withQueued(data, [
      deleted("x"),
      updated(editedPreview(y, { ...y, note: "備註", fxGainLoss: null, version: 0 })),
      updated({ ...tx("a", "2026-10-10", "expense", 80), version: 2 }),
      created(tx("n", "2026-10-21", "income", 30)),
    ]);

    expect(dayTotal(merged.transactions)).toBe(merged.summary.balance);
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
