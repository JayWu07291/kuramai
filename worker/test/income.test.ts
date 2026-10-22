import { env } from "cloudflare:test";
import { beforeAll, describe, expect, it } from "vitest";
import { api, bootstrap, income, postJson } from "./helpers";

let accounts: Awaited<ReturnType<typeof bootstrap>>;
beforeAll(async () => {
  accounts = await bootstrap();
});

async function postingsOf(txId: string) {
  const { results } = await env.DB.prepare(
    "SELECT account_id, amount FROM postings WHERE tx_id = ? ORDER BY amount DESC",
  )
    .bind(txId)
    .all<{ account_id: number; amount: number }>();
  return results;
}

describe("POST /api/transactions 收入", () => {
  it("收入產生兩筆分錄：付款帳戶 +金額、收入小類 −金額，加總為 0", async () => {
    const salary = accounts.incomeCategory("薪資");
    const cash = accounts.paymentAccount("現金");
    const tx = income({ categoryId: salary.id, amount: 30000 });

    const res = await postJson("/transactions", tx);

    expect(res.status).toBe(201);
    expect(await postingsOf(tx.id)).toEqual([
      { account_id: cash.id, amount: 30000 },
      { account_id: salary.id, amount: -30000 },
    ]);
  });

  it("收入計入交易日那個月的月收入，不計入月支出", async () => {
    await postJson("/transactions", income({ categoryId: accounts.incomeCategory("獎學金").id, date: "2023-09-15", amount: 5000 }));

    const summary: any = await (await api("/summary?month=2023-09")).json();

    expect(summary).toEqual({ month: "2023-09", expense: 0, income: 5000, balance: 5000 });
  });

  it("列表上的收入帶有收入小類和正的金額", async () => {
    await postJson(
      "/transactions",
      income({ categoryId: accounts.incomeCategory("股利").id, date: "2023-08-01", item: "0050", amount: 1200 }),
    );

    const body: any = await (await api("/transactions?month=2023-08")).json();

    expect(body.transactions).toEqual([
      expect.objectContaining({
        kind: "income",
        item: "0050",
        amount: 1200,
        category: expect.objectContaining({ name: "股利" }),
        paymentAccount: expect.objectContaining({ name: "現金" }),
      }),
    ]);
  });

  it.each([
    ["支出小類", () => accounts.category("午餐").id],
    ["付款帳戶", () => accounts.paymentAccount("郵局").id],
  ])("收入記在%s上會被拒絕，只能記在收入小類", async (_label, categoryId) => {
    const res = await postJson("/transactions", income({ categoryId: categoryId() }));

    expect(res.status).toBe(400);
    expect(((await res.json()) as any).error.code).toBe("INVALID_CATEGORY");
  });

  it("支出記在收入小類上會被拒絕", async () => {
    const res = await postJson("/transactions", {
      ...income({ categoryId: accounts.incomeCategory("薪資").id }),
      kind: "expense",
    });

    expect(res.status).toBe(400);
    expect(((await res.json()) as any).error.code).toBe("INVALID_CATEGORY");
  });

  it.each([0, -1])("金額 %d 小於等於 0 的收入被拒絕", async (amount) => {
    const res = await postJson("/transactions", income({ categoryId: accounts.incomeCategory("薪資").id, amount }));

    expect(res.status).toBe(400);
  });
});

describe("POST /api/transactions 收入冪等", () => {
  it("同一個 UUID 重送收入不會新增第二筆，也不會讓月收入重複計算", async () => {
    const tx = income({ categoryId: accounts.incomeCategory("家人給").id, date: "2023-07-07", amount: 2000 });
    await postJson("/transactions", tx);

    const again = await postJson("/transactions", tx);

    expect(again.status).toBe(200);
    expect(await postingsOf(tx.id)).toHaveLength(2);
    expect(((await (await api("/summary?month=2023-07")).json()) as any).income).toBe(2000);
  });
});
