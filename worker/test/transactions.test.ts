import { env } from "cloudflare:test";
import { beforeAll, describe, expect, it } from "vitest";
import { api, bootstrap, expense, postJson } from "./helpers";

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

describe("POST /api/transactions", () => {
  it("支出產生兩筆分錄：小類 +金額、付款帳戶 −金額，加總為 0", async () => {
    const lunch = accounts.category("午餐");
    const cash = accounts.paymentAccount("現金");
    const tx = expense({ categoryId: lunch.id, amount: 120 });

    const res = await postJson("/transactions", tx);

    expect(res.status).toBe(201);
    expect(await postingsOf(tx.id)).toEqual([
      { account_id: lunch.id, amount: 120 },
      { account_id: cash.id, amount: -120 },
    ]);
  });
});

describe("POST /api/transactions 冪等", () => {
  it("同一個 UUID 重送時回傳已存在的那一筆，不會新增第二筆", async () => {
    const tx = expense({ categoryId: accounts.category("午餐").id, amount: 120 });
    const first = await postJson("/transactions", tx);
    const created = await first.json();

    const again = await postJson("/transactions", { ...tx, amount: 999 });

    expect(again.status).toBe(200);
    expect(await again.json()).toEqual(created);
    expect(created).toMatchObject({ id: tx.id, amount: 120, item: "好吃便當" });
    expect(await postingsOf(tx.id)).toHaveLength(2);
  });
});

describe("POST /api/transactions 拒絕不合法的請求", () => {
  it.each([0, -50])("金額 %d 小於等於 0 的支出被拒絕，也不會留下交易", async (amount) => {
    const tx = expense({ categoryId: accounts.category("午餐").id, amount });

    const res = await postJson("/transactions", tx);

    expect(res.status).toBe(400);
    expect(await res.json()).toEqual({
      error: { code: "VALIDATION_ERROR", message: expect.any(String) },
    });
    expect(await postingsOf(tx.id)).toEqual([]);
  });
});

describe("POST /api/transactions 檢查欄位", () => {
  it.each([
    ["id 不是 UUID", { id: "abc" }],
    ["交易日格式錯誤", { date: "2026/10/20" }],
    ["交易日不存在", { date: "2026-02-30" }],
    ["品項不是字串", { item: 42 }],
    ["kind 不支援", { kind: "gift" }],
  ])("%s的請求被拒絕", async (_label, overrides) => {
    const res = await postJson(
      "/transactions",
      expense({ categoryId: accounts.category("午餐").id, ...overrides }),
    );

    expect(res.status).toBe(400);
    expect(((await res.json()) as any).error.code).toBe("VALIDATION_ERROR");
  });

  it.each([
    ["大類", () => accounts.group("飲食").id],
    ["付款帳戶", () => accounts.paymentAccount("郵局").id],
    ["不存在的帳戶", () => 999999],
  ])("支出記在%s上會被拒絕，只能記在支出小類", async (_label, categoryId) => {
    const res = await postJson("/transactions", expense({ categoryId: categoryId() }));

    expect(res.status).toBe(400);
    expect(((await res.json()) as any).error.code).toBe("INVALID_CATEGORY");
  });
});

describe("錯誤格式", () => {
  it("無法解析的 JSON 回傳統一的錯誤格式", async () => {
    const res = await api("/transactions", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: "{not json",
    });

    expect(res.status).toBe(400);
    expect(await res.json()).toEqual({
      error: { code: "VALIDATION_ERROR", message: expect.any(String) },
    });
  });
});

describe("未知的 API", () => {
  it("不存在的 API 路徑回傳 404 和統一的錯誤格式", async () => {
    const res = await api("/nope");

    expect(res.status).toBe(404);
    expect(await res.json()).toEqual({ error: { code: "NOT_FOUND", message: expect.any(String) } });
  });
});
