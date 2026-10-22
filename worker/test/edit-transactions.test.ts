import { env } from "cloudflare:test";
import { beforeAll, describe, expect, it } from "vitest";
import { api, bootstrap, expense, income, postJson } from "./helpers";

let accounts: Awaited<ReturnType<typeof bootstrap>>;
beforeAll(async () => {
  accounts = await bootstrap();
});

const send = (method: "PATCH" | "DELETE", id: string, body: unknown) =>
  api(`/transactions/${id}`, {
    method,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });

async function record(overrides: Record<string, unknown> = {}) {
  const res = await postJson("/transactions", expense({ categoryId: accounts.category("午餐").id, ...overrides }));
  expect(res.status).toBe(201);
  return (await res.json()) as any;
}

const summaryOf = async (month: string) => (await api(`/summary?month=${month}`)).json() as Promise<any>;
const listOf = async (month: string) => ((await (await api(`/transactions?month=${month}`)).json()) as any).transactions;

async function auditOf(txId: string) {
  const { results } = await env.DB.prepare(
    "SELECT field, old_value, new_value, reason, actor FROM audit_log WHERE tx_id = ? ORDER BY id",
  )
    .bind(txId)
    .all<{ field: string; old_value: string | null; new_value: string | null; reason: string; actor: string }>();
  return results;
}

// 每個測試用自己的月份，避免和其他測試記的交易互相影響。
describe("PATCH /api/transactions/:id", () => {
  it("修改後 version 加 1，列表和彙總都更新", async () => {
    const tx = await record({ date: "2023-01-10", amount: 120 });

    const res = await send("PATCH", tx.id, { version: 1, amount: 150, item: "排骨便當" });

    expect(res.status).toBe(200);
    expect(await res.json()).toMatchObject({ id: tx.id, version: 2, amount: 150, item: "排骨便當" });
    expect(await listOf("2023-01")).toMatchObject([{ id: tx.id, version: 2, amount: 150 }]);
    expect((await summaryOf("2023-01")).expense).toBe(150);
  });

  it("沒帶的欄位維持原本的值", async () => {
    const tag = (await (await postJson("/tags", { name: "修改測試" })).json()) as any;
    const tx = await record({ date: "2023-02-03", note: "和朋友", tagIds: [tag.id] });

    const res = await send("PATCH", tx.id, { version: 1, amount: 99 });

    expect(await res.json()).toMatchObject({
      date: "2023-02-03", item: "好吃便當", note: "和朋友", category: { id: tx.category.id }, tags: [tag],
    });
  });

  it("把交易日從這個月改到上個月，兩個月的彙總都正確", async () => {
    const tx = await record({ date: "2023-04-02", amount: 300 });
    await record({ date: "2023-04-05", amount: 40 });

    await send("PATCH", tx.id, { version: 1, date: "2023-03-28" });

    expect((await summaryOf("2023-04")).expense).toBe(40);
    expect((await summaryOf("2023-03")).expense).toBe(300);
    expect((await listOf("2023-03")).map((t: any) => t.id)).toEqual([tx.id]);
  });

  it("改小類後，分錄改記在新的小類上", async () => {
    const drink = accounts.category("飲料");
    const tx = await record({ date: "2023-05-06", amount: 65 });

    const res = await send("PATCH", tx.id, { version: 1, categoryId: drink.id });

    expect(await res.json()).toMatchObject({ category: { id: drink.id } });
    const { results } = await env.DB.prepare("SELECT account_id, amount FROM postings WHERE tx_id = ? ORDER BY amount DESC")
      .bind(tx.id)
      .all();
    expect(results).toEqual([
      { account_id: drink.id, amount: 65 },
      { account_id: tx.paymentAccount.id, amount: -65 },
    ]);
    const { results: summary } = await env.DB.prepare(
      "SELECT account_id, amount FROM monthly_summary WHERE month = '2023-05' AND amount <> 0 ORDER BY amount DESC",
    ).all();
    expect(summary).toEqual([
      { account_id: drink.id, amount: 65 },
      { account_id: tx.paymentAccount.id, amount: -65 },
    ]);
  });

  it("支出改成收入時，換到收入小類並計入月收入", async () => {
    const tx = await record({ date: "2023-06-01", amount: 500 });

    const res = await send("PATCH", tx.id, { version: 1, kind: "income", categoryId: accounts.incomeCategory("家人給").id });

    expect(await res.json()).toMatchObject({ kind: "income", paymentMethod: null });
    expect(await summaryOf("2023-06")).toMatchObject({ expense: 0, income: 500 });
  });

  it("換到現金帳戶又沒帶付款方式時，付款方式改成現金", async () => {
    const tx = await record({ date: "2023-06-15", paymentAccountId: accounts.paymentAccount("郵局").id, paymentMethod: "transfer" });

    const res = await send("PATCH", tx.id, { version: 1, paymentAccountId: accounts.paymentAccount("現金").id });

    expect(await res.json()).toMatchObject({ paymentAccount: { name: "現金" }, paymentMethod: "cash" });
  });

  it("帶舊的 version 會得到 409，附上伺服器目前的版本，交易不變", async () => {
    const tx = await record({ date: "2023-07-01", amount: 120 });
    await send("PATCH", tx.id, { version: 1, amount: 130 });

    const res = await send("PATCH", tx.id, { version: 1, amount: 999 });

    expect(res.status).toBe(409);
    expect(await res.json()).toMatchObject({
      error: { code: "VERSION_CONFLICT" },
      current: { id: tx.id, version: 2, amount: 130 },
    });
    expect((await summaryOf("2023-07")).expense).toBe(130);
  });

  it("兩個帶同一個 version 的修改同時抵達時，只有一個成功，彙總只算一次", async () => {
    const tx = await record({ date: "2021-07-20", amount: 100 });

    const results = await Promise.all([
      send("PATCH", tx.id, { version: 1, amount: 200 }),
      send("PATCH", tx.id, { version: 1, amount: 300 }),
    ]);

    expect(results.map((r) => r.status).sort()).toEqual([200, 409]);
    const saved: any = await (await api(`/transactions/${tx.id}`)).json();
    expect(saved.version).toBe(2);
    expect((await summaryOf("2021-07")).expense).toBe(saved.amount);
  });

  it("不合法的修改被拒絕，彙總不變", async () => {
    const tx = await record({ date: "2023-08-01", amount: 120 });

    const res = await send("PATCH", tx.id, { version: 1, categoryId: accounts.group("飲食").id });

    expect(res.status).toBe(400);
    expect((await summaryOf("2023-08")).expense).toBe(120);
  });

  it("收入只改付款方式時被拒絕，收入沒有付款方式", async () => {
    const res0 = await postJson("/transactions", income({ categoryId: accounts.incomeCategory("薪資").id, date: "2023-08-25" }));
    const tx: any = await res0.json();

    const res = await send("PATCH", tx.id, { version: 1, paymentMethod: "cash" });

    expect(res.status).toBe(400);
  });

  it.each([
    ["沒帶 version", { amount: 10 }],
    ["金額小於等於 0", { version: 1, amount: 0 }],
    ["交易日不存在", { version: 1, date: "2023-02-30" }],
  ])("%s的請求被拒絕", async (_label, body) => {
    const tx = await record({ date: "2023-08-20" });

    const res = await send("PATCH", tx.id, body);

    expect(res.status).toBe(400);
    expect(((await res.json()) as any).error.code).toBe("VALIDATION_ERROR");
  });

  it("不存在的交易回傳 404", async () => {
    const res = await send("PATCH", crypto.randomUUID(), { version: 1, amount: 10 });

    expect(res.status).toBe(404);
  });
});

describe("DELETE /api/transactions/:id", () => {
  it("軟刪除的交易不出現在列表和彙總裡", async () => {
    const tx = await record({ date: "2023-09-01", amount: 120 });
    await record({ date: "2023-09-02", amount: 30 });

    const res = await send("DELETE", tx.id, { version: 1 });

    expect(res.status).toBe(200);
    expect(await res.json()).toMatchObject({ id: tx.id, version: 2 });
    expect((await listOf("2023-09")).map((t: any) => t.id)).not.toContain(tx.id);
    expect((await summaryOf("2023-09")).expense).toBe(30);
    const row = await env.DB.prepare("SELECT deleted_at FROM transactions WHERE id = ?").bind(tx.id).first<any>();
    expect(row.deleted_at).not.toBeNull();
  });

  it("帶舊的 version 會得到 409，附上伺服器目前的版本，交易不會被刪掉", async () => {
    const tx = await record({ date: "2023-10-01", amount: 120 });
    await send("PATCH", tx.id, { version: 1, amount: 140 });

    const res = await send("DELETE", tx.id, { version: 1 });

    expect(res.status).toBe(409);
    expect(await res.json()).toMatchObject({ error: { code: "VERSION_CONFLICT" }, current: { version: 2, amount: 140 } });
    expect((await summaryOf("2023-10")).expense).toBe(140);
  });

  it("已經刪除的交易不能再修改或刪除", async () => {
    const tx = await record({ date: "2023-11-01" });
    await send("DELETE", tx.id, { version: 1 });

    expect((await send("DELETE", tx.id, { version: 2 })).status).toBe(404);
    expect((await send("PATCH", tx.id, { version: 2, amount: 1 })).status).toBe(404);
  });

  it("收入刪除後月收入也扣掉", async () => {
    const res = await postJson("/transactions", income({ categoryId: accounts.incomeCategory("薪資").id, date: "2023-12-05" }));
    const tx: any = await res.json();

    await send("DELETE", tx.id, { version: 1 });

    expect((await summaryOf("2023-12")).income).toBe(0);
  });
});

describe("稽核紀錄", () => {
  it("新增時寫入每個欄位的新值", async () => {
    const tx = await record({ date: "2022-01-05", amount: 120, source: "mobile" });

    const rows = await auditOf(tx.id);

    expect(rows).toContainEqual({ field: "amount", old_value: null, new_value: "120", reason: "新增", actor: "mobile" });
    expect(rows).toContainEqual({ field: "date", old_value: null, new_value: '"2022-01-05"', reason: "新增", actor: "mobile" });
    expect(rows.every((r) => r.reason === "新增")).toBe(true);
  });

  it("修改時只寫入改到的欄位，記下舊值和新值", async () => {
    const tx = await record({ date: "2022-02-05", amount: 120 });

    await send("PATCH", tx.id, { version: 1, amount: 150, date: "2022-02-05", source: "mobile" });

    expect((await auditOf(tx.id)).filter((r) => r.reason === "修改")).toEqual([
      { field: "amount", old_value: "120", new_value: "150", reason: "修改", actor: "mobile" },
    ]);
  });

  it("刪除時寫入一筆刪除紀錄", async () => {
    const tx = await record({ date: "2022-03-05" });

    await send("DELETE", tx.id, { version: 1, source: "web" });

    expect((await auditOf(tx.id)).filter((r) => r.reason === "刪除")).toEqual([
      { field: "deletedAt", old_value: null, new_value: expect.any(String), reason: "刪除", actor: "web" },
    ]);
  });

  it("版本衝突時不寫入稽核紀錄", async () => {
    const tx = await record({ date: "2022-04-05" });
    await send("PATCH", tx.id, { version: 1, amount: 10 });
    const before = (await auditOf(tx.id)).length;

    await send("PATCH", tx.id, { version: 1, amount: 20 });

    expect(await auditOf(tx.id)).toHaveLength(before);
  });
});

describe("GET /api/transactions/:id", () => {
  it("回傳這筆交易；刪除後回傳 404", async () => {
    const tx = await record({ date: "2022-05-05" });

    expect(await (await api(`/transactions/${tx.id}`)).json()).toEqual(tx);

    await send("DELETE", tx.id, { version: 1 });
    expect((await api(`/transactions/${tx.id}`)).status).toBe(404);
  });
});
