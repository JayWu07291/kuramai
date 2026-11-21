import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { dayTotal } from "../../web/src/totals";
import { type FxSource, setFxSource } from "../src/fx";
import { api, bootstrap, expense, income, newAccount, postJson, summaryOf, transfer } from "./helpers";

const MONTH = "2028-11";

let restore: FxSource;
beforeAll(() => {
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

    await record(expense({ categoryId: lunch, paymentAccountId: bank.id, paymentMethod: "card", amount: 180, date: day(1) }));
    await record(income({ categoryId: accounts.incomeCategory("薪資").id, paymentAccountId: bank.id, amount: 30000, date: day(2) }));
    await record(transfer({ fromAccountId: bank.id, toAccountId: cash.id, amount: 2000, date: day(3) }));

    const counted = await postJson(`/accounts/${cash.id}/cash-count`, { actualAmount: 1850, date: day(4), source: "web" });
    expect(counted.status).toBe(201);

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
