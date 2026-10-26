import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { dayTotal } from "../../web/src/totals";
import { type FxSource, setFxSource } from "../src/fx";
import { api, bootstrap, expense, income, newAccount, postJson, summaryOf, transfer } from "./helpers";

// 首頁的列表和月份彙總要對得上：計入月支出或月收入的金額，列表上一定看得到、也算進合計（#83）。
// 現金盤點（#67 之前）和匯兌損益（#77 之前）都曾經計入月支出，列表卻看不到，直到實機驗收才發現。
// 這裡用首頁同一份合計邏輯（web/src/totals.ts）算一個月的列表，和 /api/summary 比。

const MONTH = "2028-11";

let restore: FxSource;
beforeAll(() => {
  // 換回台幣和付款都依換匯成本計算，用不到市場匯率；抓得到也只會是這個固定值。
  restore = setFxSource(async () => 0.2134);
});
afterAll(() => setFxSource(restore));

async function record(body: Record<string, unknown>) {
  const res = await postJson("/transactions", body);
  expect(res.status).toBe(201);
  return res.json() as Promise<any>;
}

describe("列表和月份彙總對得上（#83）", () => {
  it("一個月各種交易的列表合計，等於月收入 − 月支出", async () => {
    const accounts = await bootstrap();
    const lunch = accounts.category("午餐").id;
    const bank = await newAccount();
    const cash = await newAccount({ isCash: true });
    const jpy = await newAccount({ isCash: true, currency: "JPY" });
    const day = (d: number) => `${MONTH}-${String(d).padStart(2, "0")}`;

    // 一般的支出、收入，和台幣帳戶之間的轉帳（轉帳不算收支）。
    await record(expense({ categoryId: lunch, paymentAccountId: bank.id, paymentMethod: "card", amount: 180, date: day(1) }));
    await record(income({ categoryId: accounts.incomeCategory("薪資").id, paymentAccountId: bank.id, amount: 30000, date: day(2) }));
    await record(transfer({ fromAccountId: bank.id, toAccountId: cash.id, amount: 2000, date: day(3) }));

    // 現金盤點：錢包比帳上少 150，記成未記錄的現金支出。
    const counted = await postJson(`/accounts/${cash.id}/cash-count`, { actualAmount: 1850, date: day(4), source: "web" });
    expect(counted.status).toBe(201);

    // 台幣換日圓、用日圓付款，再把剩下的換回台幣，產生匯兌損益。
    await record(transfer({ fromAccountId: bank.id, toAccountId: jpy.id, amount: 14500, toAmount: 50000, date: day(5) }));
    await record(
      expense({ categoryId: lunch, paymentAccountId: jpy.id, paymentMethod: "cash", currency: "JPY", amount: 40000, date: day(6) }),
    );
    const back = await record(transfer({ fromAccountId: jpy.id, toAccountId: bank.id, amount: 10000, toAmount: 2800, date: day(7) }));
    expect(back.fxGainLoss).toMatchObject({ amount: 100 });

    const list: any = await (await api(`/transactions?month=${MONTH}`)).json();
    const summary = await summaryOf(MONTH);

    expect(list.transactions.map((t: any) => t.kind)).toEqual(
      expect.arrayContaining(["expense", "income", "transfer", "cash_count"]),
    );
    expect(dayTotal(list.transactions)).toBe(summary.income - summary.expense);
  });
});
