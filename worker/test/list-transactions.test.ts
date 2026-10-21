import { beforeAll, describe, expect, it } from "vitest";
import { api, bootstrap, expense, postJson } from "./helpers";

let accounts: Awaited<ReturnType<typeof bootstrap>>;
beforeAll(async () => {
  accounts = await bootstrap();
});

async function record(date: string, item: string) {
  const res = await postJson("/transactions", expense({ categoryId: accounts.category("晚餐").id, date, item }));
  expect(res.status).toBe(201);
}

describe("GET /api/transactions?month=", () => {
  it("只列出該月的交易，依交易日由新到舊排序", async () => {
    await record("2025-03-05", "三月五日");
    await record("2025-02-28", "二月底");
    await record("2025-03-31", "三月底");
    await record("2025-04-01", "四月一日");
    await record("2025-03-12", "三月十二日");

    const res = await api("/transactions?month=2025-03");

    expect(res.status).toBe(200);
    const body: any = await res.json();
    expect(body.transactions.map((t: any) => [t.date, t.item])).toEqual([
      ["2025-03-31", "三月底"],
      ["2025-03-12", "三月十二日"],
      ["2025-03-05", "三月五日"],
    ]);
  });

  it("列表上的每筆交易帶有小類圖示、品項和金額", async () => {
    await postJson(
      "/transactions",
      expense({ categoryId: accounts.category("飲料").id, date: "2025-05-02", item: "珍奶", amount: 65 }),
    );

    const body: any = await (await api("/transactions?month=2025-05")).json();

    expect(body.transactions).toEqual([
      expect.objectContaining({
        item: "珍奶",
        amount: 65,
        category: expect.objectContaining({ name: "飲料", icon: "cup-soda" }),
        paymentAccount: expect.objectContaining({ name: "現金" }),
        status: "pending",
      }),
    ]);
  });

  it.each(["", "2025-13", "2025-3", "abc"])("month=%s 格式錯誤時被拒絕", async (month) => {
    const res = await api(`/transactions?month=${month}`);

    expect(res.status).toBe(400);
    expect(((await res.json()) as any).error.code).toBe("VALIDATION_ERROR");
  });
});
