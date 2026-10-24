import { env } from "cloudflare:test";
import { beforeAll, describe, expect, it } from "vitest";
import { api, bootstrap, expense, postJson, transfer } from "./helpers";

let accounts: Awaited<ReturnType<typeof bootstrap>>;
let post: { id: number }, cash: { id: number }, esun: { id: number };
beforeAll(async () => {
  accounts = await bootstrap();
  post = accounts.paymentAccount("郵局");
  cash = accounts.paymentAccount("現金");
  esun = accounts.paymentAccount("玉山綜存");
});

const send = (method: "PATCH" | "DELETE", id: string, body: unknown) =>
  api(`/transactions/${id}`, {
    method,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });

async function postingsOf(txId: string) {
  const { results } = await env.DB.prepare(
    "SELECT account_id, amount FROM postings WHERE tx_id = ? ORDER BY amount DESC",
  )
    .bind(txId)
    .all<{ account_id: number; amount: number }>();
  return results;
}

const summaryOf = async (month: string) => (await api(`/summary?month=${month}`)).json() as Promise<any>;
const errorCode = async (res: Response) => ((await res.json()) as any).error.code;

/** 一個外幣現金帳戶；排在最後，不影響預設的付款帳戶。 */
async function jpyCash(): Promise<number> {
  const row = await env.DB.prepare(
    "INSERT INTO accounts (type, name, currency, is_cash, sort_order) VALUES ('asset', ?, 'JPY', 1, 99) RETURNING id",
  )
    .bind(`現金（JPY）${crypto.randomUUID()}`)
    .first<{ id: number }>();
  return row!.id;
}

// 每個測試用自己的月份，避免和其他測試記的交易互相影響。
describe("POST /api/transactions 轉帳", () => {
  it("轉帳產生兩筆加總為 0 的分錄：轉入帳戶 +金額、轉出帳戶 −金額", async () => {
    const tx = transfer({ fromAccountId: post.id, toAccountId: cash.id, amount: 3000 });

    const res = await postJson("/transactions", tx);

    expect(res.status).toBe(201);
    expect(await postingsOf(tx.id)).toEqual([
      { account_id: cash.id, amount: 3000 },
      { account_id: post.id, amount: -3000 },
    ]);
  });

  it("回傳的轉帳帶有轉出和轉入帳戶，沒有小類和付款方式", async () => {
    const tx = transfer({ fromAccountId: post.id, toAccountId: esun.id, amount: 5000, note: "每月存款" });

    const body: any = await (await postJson("/transactions", tx)).json();

    expect(body).toMatchObject({
      id: tx.id,
      kind: "transfer",
      amount: 5000,
      note: "每月存款",
      fromAccount: { id: post.id, name: "郵局" },
      toAccount: { id: esun.id, name: "玉山綜存" },
    });
    expect(body).not.toHaveProperty("category");
    expect(body).not.toHaveProperty("paymentMethod");
  });

  it("轉出和轉入是同一個帳戶時拒絕", async () => {
    const tx = transfer({ fromAccountId: post.id, toAccountId: post.id });

    const res = await postJson("/transactions", tx);

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("SAME_ACCOUNT");
    expect(await postingsOf(tx.id)).toEqual([]);
  });

  it("兩個帳戶幣別不同時拒絕，並說明跨幣別的兌換還不支援", async () => {
    const jpy = await jpyCash();

    const res = await postJson("/transactions", transfer({ fromAccountId: post.id, toAccountId: jpy }));

    expect(res.status).toBe(400);
    const { error } = (await res.json()) as any;
    expect(error.code).toBe("CURRENCY_MISMATCH");
    expect(error.message).toContain("TWD");
    expect(error.message).toContain("JPY");
  });

  it.each([
    ["沒帶轉出帳戶", { fromAccountId: undefined }],
    ["沒帶轉入帳戶", { toAccountId: undefined }],
  ])("%s時拒絕", async (_label, ids) => {
    const res = await postJson("/transactions", transfer({ fromAccountId: post.id, toAccountId: cash.id, ...ids }));

    expect(res.status).toBe(400);
  });

  it("轉出或轉入不是付款帳戶時拒絕", async () => {
    const res = await postJson(
      "/transactions",
      transfer({ fromAccountId: post.id, toAccountId: accounts.category("午餐").id }),
    );

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("INVALID_PAYMENT_ACCOUNT");
  });

  it("帶了小類或付款方式時拒絕：轉帳沒有這兩個欄位", async () => {
    const res = await postJson(
      "/transactions",
      transfer({ fromAccountId: post.id, toAccountId: cash.id, categoryId: accounts.category("午餐").id }),
    );

    expect(res.status).toBe(400);
  });

  it("金額小於等於 0 時拒絕", async () => {
    const res = await postJson("/transactions", transfer({ fromAccountId: post.id, toAccountId: cash.id, amount: 0 }));

    expect(res.status).toBe(400);
  });

  it("轉帳不影響月支出和月收入", async () => {
    await postJson("/transactions", expense({ categoryId: accounts.category("午餐").id, date: "2022-11-03", amount: 150 }));
    await postJson("/transactions", transfer({ fromAccountId: post.id, toAccountId: cash.id, date: "2022-11-04", amount: 2000 }));

    expect(await summaryOf("2022-11")).toEqual({ month: "2022-11", expense: 150, income: 0, balance: -150 });
  });

  it("轉帳不改變支出的預設付款帳戶", async () => {
    await postJson(
      "/transactions",
      expense({ categoryId: accounts.category("午餐").id, paymentAccountId: esun.id, paymentMethod: "card" }),
    );
    await postJson("/transactions", transfer({ fromAccountId: post.id, toAccountId: cash.id }));

    const body: any = await (await api("/bootstrap")).json();

    expect(body.paymentDefaults.expense).toEqual({ accountId: esun.id, method: "card" });
  });

  it("列表上的轉帳標出轉出和轉入帳戶", async () => {
    await postJson("/transactions", transfer({ fromAccountId: esun.id, toAccountId: cash.id, date: "2022-10-05", amount: 1000 }));

    const body: any = await (await api("/transactions?month=2022-10")).json();

    expect(body.transactions).toEqual([
      expect.objectContaining({
        kind: "transfer",
        amount: 1000,
        fromAccount: { id: esun.id, name: "玉山綜存" },
        toAccount: { id: cash.id, name: "現金" },
      }),
    ]);
  });

  it("同一個 UUID 重送不會新增第二筆", async () => {
    const tx = transfer({ fromAccountId: post.id, toAccountId: cash.id });

    await postJson("/transactions", tx);
    const again = await postJson("/transactions", tx);

    expect(again.status).toBe(200);
    expect(await postingsOf(tx.id)).toHaveLength(2);
  });
});

describe("PATCH /api/transactions/:id 轉帳", () => {
  async function record(overrides: Record<string, unknown> = {}) {
    const res = await postJson("/transactions", transfer({ fromAccountId: post.id, toAccountId: cash.id, ...overrides }));
    expect(res.status).toBe(201);
    return (await res.json()) as any;
  }

  it("可以改金額和帳戶，分錄整組換掉", async () => {
    const tx = await record({ date: "2022-09-01" });

    const res = await send("PATCH", tx.id, { version: 1, amount: 800, toAccountId: esun.id });

    expect(res.status).toBe(200);
    expect(await res.json()).toMatchObject({
      version: 2, amount: 800, fromAccount: { id: post.id }, toAccount: { id: esun.id },
    });
    expect(await postingsOf(tx.id)).toEqual([
      { account_id: esun.id, amount: 800 },
      { account_id: post.id, amount: -800 },
    ]);
  });

  it("改成轉出和轉入相同時拒絕", async () => {
    const tx = await record({ date: "2022-09-02" });

    const res = await send("PATCH", tx.id, { version: 1, fromAccountId: cash.id });

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("SAME_ACCOUNT");
  });

  it("轉帳不能改成支出，支出也不能改成轉帳", async () => {
    const tx = await record({ date: "2022-09-03" });
    const spent: any = await (
      await postJson("/transactions", expense({ categoryId: accounts.category("午餐").id, date: "2022-09-03" }))
    ).json();

    const toExpense = await send("PATCH", tx.id, { version: 1, kind: "expense", categoryId: accounts.category("午餐").id });
    const toTransfer = await send("PATCH", spent.id, { version: 1, kind: "transfer", fromAccountId: post.id, toAccountId: cash.id });

    expect(toExpense.status).toBe(400);
    expect(toTransfer.status).toBe(400);
  });

  it("寫入稽核紀錄，記下改了哪個帳戶", async () => {
    const tx = await record({ date: "2022-09-04" });

    await send("PATCH", tx.id, { version: 1, fromAccountId: esun.id });

    const { results } = await env.DB.prepare(
      "SELECT field, old_value, new_value FROM audit_log WHERE tx_id = ? AND reason = '修改'",
    )
      .bind(tx.id)
      .all();
    expect(results).toEqual([{ field: "fromAccountId", old_value: String(post.id), new_value: String(esun.id) }]);
  });

  it("刪除轉帳後不出現在列表，並寫入稽核紀錄", async () => {
    const tx = await record({ date: "2022-08-01" });

    const res = await send("DELETE", tx.id, { version: 1 });

    expect(res.status).toBe(200);
    const body: any = await (await api("/transactions?month=2022-08")).json();
    expect(body.transactions).toEqual([]);
    const audit = await env.DB.prepare("SELECT field FROM audit_log WHERE tx_id = ? AND reason = '刪除'").bind(tx.id).all();
    expect(audit.results).toEqual([{ field: "deletedAt" }]);
  });

  it("改交易日跨月、刪除後，兩個月的彙總都正確，月支出和月收入一直是 0", async () => {
    const assetSums = async (month: string) => {
      const { results } = await env.DB.prepare(
        "SELECT account_id, amount FROM monthly_summary WHERE month = ? AND amount <> 0 ORDER BY amount DESC",
      )
        .bind(month)
        .all();
      return results;
    };
    const tx = await record({ date: "2022-07-10", amount: 600 });

    await send("PATCH", tx.id, { version: 1, date: "2022-06-30" });

    expect(await assetSums("2022-07")).toEqual([]);
    expect(await assetSums("2022-06")).toEqual([
      { account_id: cash.id, amount: 600 },
      { account_id: post.id, amount: -600 },
    ]);
    expect(await summaryOf("2022-06")).toEqual({ month: "2022-06", expense: 0, income: 0, balance: 0 });

    await send("DELETE", tx.id, { version: 2 });

    expect(await assetSums("2022-06")).toEqual([]);
  });
});
