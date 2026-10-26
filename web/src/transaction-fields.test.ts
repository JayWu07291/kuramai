import { describe, expect, it } from "vitest";
import type { CategorizedTransaction, NewCategorized, NewTransfer, TransactionFields, TransferTransaction } from "../../worker/src/transactions";
import type { Bootstrap, EntryTransaction } from "./api";
import { startEditing, submissionOf } from "./entry-draft";
import { expenseTransaction } from "./test-fixtures";

// 交易的每個可修改欄位，在記帳頁也要走完整條路：從交易開始的草稿帶得回來，送出的修改和離線預覽也帶得出來。
// 新增欄位時，`covered` 的型別檢查會要求先把它加進情境；草稿或預覽漏掉它時，往返後的欄位就對不上。

const accounts = [
  { id: 2, name: "郵局", icon: null, currency: "TWD", isCash: false },
  { id: 7, name: "日圓活存", icon: null, currency: "JPY", isCash: false },
];
const bootstrap: Bootstrap = {
  expenseGroups: [],
  incomeGroups: [],
  paymentAccounts: accounts,
  paymentDefaults: { expense: { accountId: 2, method: "card" }, income: { accountId: 2 } },
  tags: [{ id: 4, name: "旅行" }],
};
const common = { id: "a", source: "mobile" as const, date: "2026-10-20", note: "和朋友", tagIds: [4] };

const epay: NewCategorized = {
  ...common,
  kind: "expense",
  item: "拉麵",
  categoryId: 11,
  paymentAccountId: 2,
  paymentMethod: "epay",
  currency: "JPY",
  amount: 1000,
  homeAmount: 220,
};
const exchange: NewTransfer = { ...common, kind: "transfer", item: "換日圓", fromAccountId: 2, toAccountId: 7, amount: 3000, toAmount: 13000 };

// 新增欄位時這裡會型別錯誤：先在情境裡給它一個不是預設值的值。
const covered: Record<keyof TransactionFields, unknown> = { ...epay, ...exchange };
void covered;

// 伺服器上的同一筆交易（讀回來的樣子）。
const { category: _c, paymentAccount: _p, paymentMethod: _m, homeAmount: _h, isEstimate: _e, ...base } = expenseTransaction();
const shared = { ...base, id: "a", date: "2026-10-20", note: "和朋友", tags: [{ id: 4, name: "旅行" }], version: 3 };
const epayTx: CategorizedTransaction = {
  ...shared,
  kind: "expense",
  item: "拉麵",
  amount: 220,
  isEstimate: false,
  foreign: { currency: "JPY", amount: 1000, rate: 0.22 },
  category: { id: 11, name: "午餐", icon: null, color: null },
  paymentAccount: { id: 2, name: "郵局" },
  paymentMethod: "epay",
  homeAmount: 220,
};
const exchangeTx: TransferTransaction = {
  ...shared,
  kind: "transfer",
  item: "換日圓",
  amount: 3000,
  fromAccount: { id: 2, name: "郵局" },
  toAccount: { id: 7, name: "日圓活存" },
  exchange: { from: { currency: "TWD", amount: 3000 }, to: { currency: "JPY", amount: 13000 }, rate: 3000 / 13000 },
  foreign: null,
  fxGainLoss: null,
};

/** 從交易開始草稿，不改任何東西就送出：回傳修改的欄位和離線預覽。 */
function roundTrip(tx: EntryTransaction) {
  const change = submissionOf(startEditing(tx, bootstrap), { id: "unused", source: "mobile", now: "2026-10-20T00:00:00.000Z" });
  if (change?.type !== "update") throw new Error("沒有要送出的修改");
  const { version: _version, source: _source, ...fields } = change.patch;
  return { fields, preview: change.preview as EntryTransaction };
}

const { id: _id, source: _source, ...epayFields } = epay;
const { id: _id2, source: _source2, ...exchangeFields } = exchange;

describe("記帳頁的交易欄位往返", () => {
  it.each([
    ["epay", epayTx, epayFields],
    ["exchange", exchangeTx, exchangeFields],
  ] as const)("%s：從交易開始的草稿送出每個欄位，預覽再開始一次也帶得回來", (_name, tx, fields) => {
    const first = roundTrip(tx);
    expect(first.fields).toEqual(fields);

    expect(roundTrip(first.preview).fields).toEqual(fields);
  });
});
