import { beforeAll, describe, expect, it } from "vitest";
import { api, bootstrap, expense, income, postJson } from "./helpers";

let accounts: Awaited<ReturnType<typeof bootstrap>>;
beforeAll(async () => {
  accounts = await bootstrap();
});

const patch = (id: number, body: unknown) =>
  api(`/accounts/${id}`, { method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

const errorCode = async (res: Response) => ((await res.json()) as any).error.code;

const today = () => new Date().toISOString().slice(0, 10);

const daysAgo = (n: number) => new Date(Date.now() - n * 86_400_000).toISOString().slice(0, 10);

async function newCategory(type: "expense" | "income", group: string, overrides: Record<string, unknown> = {}): Promise<any> {
  const parentId = type === "income" ? accounts.incomeGroup(group).id : accounts.group(group).id;
  const res = await postJson("/accounts", {
    type, parentId, name: `小類${crypto.randomUUID().slice(0, 6)}`, icon: "gift", color: "#3f6fa3", ...overrides,
  });
  expect(res.status).toBe(201);
  return res.json();
}

async function record(tx: Record<string, unknown>) {
  const res = await postJson("/transactions", tx);
  expect(res.status).toBe(201);
  return tx;
}

/** bootstrap 裡某個小類的樣子；不在 bootstrap 裡（例如封存了）時是 undefined。 */
async function inBootstrap(id: number): Promise<any> {
  const body: any = await (await api("/bootstrap")).json();
  return [...body.expenseGroups, ...body.incomeGroups].flatMap((g: any) => g.categories).find((c: any) => c.id === id);
}

describe("收入小類", () => {
  it("可以在收入大類底下新增，馬上出現在 bootstrap 並能記收入", async () => {
    const created = await newCategory("income", "買賣", { name: "二手拍賣" });

    expect(created).toMatchObject({ name: "二手拍賣", groupId: accounts.incomeGroup("買賣").id, archived: false });
    const body: any = await (await api("/bootstrap")).json();
    const trade = body.incomeGroups.find((g: any) => g.name === "買賣");
    expect(trade.categories.map((c: any) => c.id)).toContain(created.id);
    await record(income({ categoryId: created.id }));
  });

  it("可以改名、搬到別的收入大類和封存", async () => {
    const created = await newCategory("income", "其他");

    const moved = await patch(created.id, { name: "接案", parentId: accounts.incomeGroup("薪水").id });
    expect(moved.status).toBe(200);
    expect(await moved.json()).toMatchObject({ name: "接案", groupId: accounts.incomeGroup("薪水").id });

    expect((await patch(created.id, { archived: true })).status).toBe(200);
    expect(await inBootstrap(created.id)).toBeUndefined();
  });

  it("收入小類不能搬到支出大類，支出小類也不能搬到收入大類", async () => {
    const incomeCategory = await newCategory("income", "其他");
    const expenseCategory = await newCategory("expense", "飲食");

    const toExpense = await patch(incomeCategory.id, { parentId: accounts.group("飲食").id });
    const toIncome = await patch(expenseCategory.id, { parentId: accounts.incomeGroup("其他").id });

    expect(toExpense.status).toBe(400);
    expect(await errorCode(toExpense)).toBe("INVALID_GROUP");
    expect(toIncome.status).toBe(400);
    expect(await errorCode(toIncome)).toBe("INVALID_GROUP");
  });

  it("新增時大類的種類要和 type 一樣", async () => {
    const res = await postJson("/accounts", {
      type: "income", parentId: accounts.group("飲食").id, name: "錯的大類", icon: "gift", color: "#3f6fa3",
    });

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("INVALID_GROUP");
  });

  it("收入小類和支出小類可以同名，同種類裡不行", async () => {
    expect((await newCategory("income", "其他", { name: "午餐" })).name).toBe("午餐");

    const res = await postJson("/accounts", {
      type: "income", parentId: accounts.incomeGroup("薪水").id, name: "薪資", icon: "gift", color: "#3f6fa3",
    });
    expect(res.status).toBe(409);
    expect(await errorCode(res)).toBe("DUPLICATE_CATEGORY_NAME");
  });

  it("不能新增、修改或刪除收入大類", async () => {
    const created = await postJson("/accounts", { type: "income", name: "利息", icon: "gift", color: "#3f6fa3" });
    const patched = await patch(accounts.incomeGroup("投資").id, { name: "理財" });
    const deleted = await api(`/accounts/${accounts.incomeGroup("投資").id}`, { method: "DELETE" });

    for (const res of [created, patched, deleted]) {
      expect(res.status).toBe(403);
      expect(await errorCode(res)).toBe("FIXED_GROUP");
    }
  });
});

describe("使用頻率", () => {
  it("每個小類的 uses 是最近 90 天（依交易日）的交易筆數", async () => {
    const created = await newCategory("expense", "娛樂");
    await record(expense({ categoryId: created.id, date: today() }));
    await record(expense({ categoryId: created.id, date: daysAgo(89) }));
    await record(expense({ categoryId: created.id, date: daysAgo(91) }));

    expect((await inBootstrap(created.id)).uses).toBe(2);
  });

  it("刪掉的交易不算", async () => {
    const created = await newCategory("income", "投資");
    const tx = await record(income({ categoryId: created.id, date: today() }));
    await record(income({ categoryId: created.id, date: today() }));

    await api(`/transactions/${tx.id}`, {
      method: "DELETE", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ version: 1 }),
    });

    expect((await inBootstrap(created.id)).uses).toBe(1);
  });

  it("沒用過的小類 uses 是 0", async () => {
    const created = await newCategory("expense", "交通");

    expect((await inBootstrap(created.id)).uses).toBe(0);
  });

  it("分類頁也帶 uses，並列出收入大類", async () => {
    const created = await newCategory("income", "薪水");
    await record(income({ categoryId: created.id, date: today() }));

    const body: any = await (await api("/accounts/categories")).json();

    expect(body.incomeGroups.map((g: any) => g.name)).toEqual(["薪水", "買賣", "投資", "其他"]);
    const salary = body.incomeGroups.find((g: any) => g.name === "薪水");
    expect(salary.categories.find((c: any) => c.id === created.id)).toMatchObject({ uses: 1, archived: false });
  });
});
