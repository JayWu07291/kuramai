import { beforeAll, describe, expect, it } from "vitest";
import { api, bootstrap, expense, postJson } from "./helpers";

let accounts: Awaited<ReturnType<typeof bootstrap>>;
beforeAll(async () => {
  accounts = await bootstrap();
});

// 每個測試用自己的月份，避免和其他測試記的交易互相影響。
async function record(date: string, amount: number, category = "午餐") {
  const tx = expense({ categoryId: accounts.category(category).id, date, amount });
  const res = await postJson("/transactions", tx);
  expect(res.status).toBe(201);
  return tx;
}

const summaryOf = async (month: string) => (await api(`/summary?month=${month}`)).json() as Promise<any>;

describe("GET /api/summary?month=", () => {
  it("沒有交易的月份，月支出、月收入和結餘都是 0", async () => {
    const res = await api("/summary?month=2024-01");

    expect(res.status).toBe(200);
    expect(await res.json()).toEqual({ month: "2024-01", expense: 0, income: 0, balance: 0 });
  });

  it("新增支出後，月支出是該月所有支出的合計", async () => {
    await record("2024-02-03", 120);
    await record("2024-02-17", 65, "飲料");

    expect((await summaryOf("2024-02")).expense).toBe(185);
  });

  it("結餘是月收入減月支出", async () => {
    await record("2024-07-08", 450);

    const summary = await summaryOf("2024-07");

    expect(summary.balance).toBe(summary.income - summary.expense);
    expect(summary.balance).toBe(-450);
  });

  it("月支出依交易日計算：只算交易日落在該月的交易", async () => {
    await record("2024-03-31", 300);
    await record("2024-04-01", 50);

    expect((await summaryOf("2024-03")).expense).toBe(300);
    expect((await summaryOf("2024-04")).expense).toBe(50);
  });

  it("同一個 UUID 重送不會讓月支出重複計算", async () => {
    const tx = await record("2024-05-10", 87);

    const again = await postJson("/transactions", tx);

    expect(again.status).toBe(200);
    expect((await summaryOf("2024-05")).expense).toBe(87);
  });

  it("被拒絕的交易不會計入月支出", async () => {
    const res = await postJson("/transactions", expense({ categoryId: accounts.group("飲食").id, date: "2024-06-01" }));

    expect(res.status).toBe(400);
    expect((await summaryOf("2024-06")).expense).toBe(0);
  });

  it.each(["", "2024-13", "2024-6", "abc"])("month=%s 格式錯誤時被拒絕", async (month) => {
    const res = await api(`/summary?month=${month}`);

    expect(res.status).toBe(400);
    expect(((await res.json()) as any).error.code).toBe("VALIDATION_ERROR");
  });
});
