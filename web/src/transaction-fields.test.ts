import { describe, expect, it } from "vitest";
import type { NewCategorized, NewTransfer, TransactionFields } from "../../worker/src/transactions";
import type { Bootstrap, EntryTransaction } from "./api";
import { type EditInit, editEntry } from "./entry-params";
import { previewOf } from "./queued";

// 交易的每個可修改欄位，在記帳頁也要走完整條路：離線預覽（previewOf）帶得出來，編輯（editEntry）帶得回來。
// 新增欄位時，`covered` 的型別檢查會要求先把它加進情境；預覽或編輯漏掉它時，往返後的欄位就對不上。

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
const category = { id: 11, name: "午餐", icon: null, color: null };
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

/** 編輯畫面的初始值換回送出的欄位。 */
function fieldsOf(init: EditInit): Partial<TransactionFields> {
  const common = { kind: init.kind, date: init.date, item: init.item, note: init.note || null, tagIds: init.tagIds, amount: Number(init.expr) };
  const second = init.toExpr === "" ? null : Number(init.toExpr);
  if (init.kind === "transfer") return { ...common, ...init.transfer, toAmount: second };
  return {
    ...common,
    categoryId: init.categoryId ?? undefined,
    paymentAccountId: init.payment.accountId,
    paymentMethod: init.payment.method,
    currency: init.currency,
    homeAmount: second,
  };
}

const { id: _id, source: _source, ...epayFields } = epay;
const { id: _id2, source: _source2, ...exchangeFields } = exchange;

describe("記帳頁的交易欄位往返", () => {
  it.each([
    ["epay", epay, epayFields],
    ["exchange", exchange, exchangeFields],
  ] as const)("%s：預覽後再編輯，每個欄位都帶得回來", (_name, body, fields) => {
    const preview = previewOf(body, { category, accounts, tags: bootstrap.tags }, "2026-10-20T00:00:00.000Z");

    expect(fieldsOf(editEntry(preview as EntryTransaction, bootstrap))).toEqual(fields);
  });
});
