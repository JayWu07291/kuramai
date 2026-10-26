import { env } from "cloudflare:test";
import { beforeAll, describe, expect, it } from "vitest";
import { api, balanceOf, bootstrap, errorCode, expense, newAccount, postJson, summaryOf } from "./helpers";

let lunchId: number;
beforeAll(async () => {
  lunchId = (await bootstrap()).category("午餐").id;
});

const newCashAccount = () => newAccount({ isCash: true });
const balance = async (id: number): Promise<number> => (await balanceOf(id)).balance;
const monthlyExpense = async (month: string): Promise<number> => (await summaryOf(month)).expense;

const count = (id: number, body: Record<string, unknown>) =>
  postJson(`/accounts/${id}/cash-count`, { date: "2026-10-20", source: "web", ...body });

async function record(overrides: Record<string, unknown>) {
  const res = await postJson("/transactions", expense({ categoryId: lunchId, paymentMethod: "cash", ...overrides }));
  expect(res.status).toBe(201);
}

/** 先在現金帳戶記一筆期初餘額，帳上餘額才有東西可比。 */
async function cashAccountWith(balance: number, date = "2026-10-01"): Promise<any> {
  const account = await newCashAccount();
  const res = await api(`/accounts/${account.id}/opening-balance`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ amount: balance, date, source: "web" }),
  });
  expect(res.status).toBe(200);
  return account;
}

describe("POST /api/accounts/:id/cash-count", () => {
  it("dryRun 只回傳帳上餘額和差額，不寫入任何東西", async () => {
    const account = await cashAccountWith(1000);
    const before = await monthlyExpense("2026-10");

    const res = await count(account.id, { actualAmount: 900, dryRun: true });

    expect(res.status).toBe(200);
    expect(await res.json()).toMatchObject({ bookBalance: 1000, difference: 100, transactionId: null });
    expect(await balance(account.id)).toBe(1000);
    expect(await monthlyExpense("2026-10")).toBe(before);
  });

  it("錢包比帳上少 100 元：記一筆 +100 的未記錄的現金支出，月支出增加 100", async () => {
    const account = await cashAccountWith(1000);
    const before = await monthlyExpense("2026-10");

    const res = await count(account.id, { actualAmount: 900 });

    expect(res.status).toBe(201);
    const body: any = await res.json();
    expect(body).toMatchObject({ bookBalance: 1000, difference: 100 });
    expect(body.transactionId).toEqual(expect.any(String));
    expect(await monthlyExpense("2026-10")).toBe(before + 100);
    expect(await balance(account.id)).toBe(900);
  });

  it("錢包比帳上多 50 元：記一筆 −50 的支出，月支出減少 50", async () => {
    const account = await cashAccountWith(1000);
    const before = await monthlyExpense("2026-10");

    const res = await count(account.id, { actualAmount: 1050 });

    expect(res.status).toBe(201);
    expect(await res.json()).toMatchObject({ bookBalance: 1000, difference: -50 });
    expect(await monthlyExpense("2026-10")).toBe(before - 50);
    expect(await balance(account.id)).toBe(1050);
  });

  it("差額為 0 時不產生交易", async () => {
    const account = await cashAccountWith(1000);
    const before = await monthlyExpense("2026-10");

    const res = await count(account.id, { actualAmount: 1000 });

    expect(res.status).toBe(200);
    expect(await res.json()).toMatchObject({ bookBalance: 1000, difference: 0, transactionId: null });
    expect(await monthlyExpense("2026-10")).toBe(before);
  });

  it("盤點後，現金帳戶的餘額等於輸入的實際金額，帳上餘額算進記過的支出", async () => {
    const account = await cashAccountWith(2000);
    await record({ paymentAccountId: account.id, amount: 120 });

    const res = await count(account.id, { actualAmount: 1500 });

    expect(await res.json()).toMatchObject({ bookBalance: 1880, difference: 380 });
    expect(await balance(account.id)).toBe(1500);
  });

  it("差額記在盤點日的月份", async () => {
    const account = await cashAccountWith(1000);
    const october = await monthlyExpense("2026-10");
    const november = await monthlyExpense("2026-11");

    await count(account.id, { actualAmount: 800, date: "2026-11-02" });

    expect(await monthlyExpense("2026-10")).toBe(october);
    expect(await monthlyExpense("2026-11")).toBe(november + 200);
  });

  it("帳上餘額只算到盤點日當天，之後的交易不算", async () => {
    const account = await cashAccountWith(1000);
    await record({ paymentAccountId: account.id, amount: 300, date: "2026-10-25" });

    const res = await count(account.id, { actualAmount: 1000, date: "2026-10-20", dryRun: true });

    expect(await res.json()).toMatchObject({ bookBalance: 1000, difference: 0 });
  });

  it("盤點的交易出現在交易列表：記在「未記錄的現金支出」，帶著實際金額", async () => {
    const account = await cashAccountWith(1000);
    const res = await count(account.id, { actualAmount: 990, date: "2026-10-21" });
    const { transactionId } = (await res.json()) as any;

    const list: any = await (await api("/transactions?month=2026-10")).json();

    expect(list.transactions.find((t: any) => t.id === transactionId)).toMatchObject({
      kind: "cash_count",
      date: "2026-10-21",
      item: "現金盤點",
      amount: 10,
      isEstimate: false,
      foreign: null,
      category: { name: "未記錄的現金支出" },
      account: { id: account.id },
      actualAmount: 990,
      version: 1,
    });
  });

  it("錢包比帳上多時，列表上的金額是負的", async () => {
    const account = await cashAccountWith(1000);
    const { transactionId } = (await (await count(account.id, { actualAmount: 1050, date: "2026-10-21" })).json()) as any;

    expect(await (await api(`/transactions/${transactionId}`)).json()).toMatchObject({ kind: "cash_count", amount: -50 });
  });

  it("銀行帳戶不能做現金盤點", async () => {
    const res = await postJson("/accounts", { name: `測試銀行 ${crypto.randomUUID().slice(0, 8)}` });
    const bank: any = await res.json();

    const counted = await count(bank.id, { actualAmount: 100 });

    expect(counted.status).toBe(400);
    expect(await errorCode(counted)).toBe("NOT_CASH_ACCOUNT");
  });

  it("封存的現金帳戶不能做現金盤點", async () => {
    const account = await cashAccountWith(1000);
    const archived = await api(`/accounts/${account.id}`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ archived: true }),
    });
    expect(archived.status).toBe(200);

    const res = await count(account.id, { actualAmount: 900 });

    expect(res.status).toBe(409);
    expect(await errorCode(res)).toBe("ARCHIVED_ACCOUNT");
  });

  it("找不到帳戶時回傳 404", async () => {
    const res = await count(999999, { actualAmount: 100 });

    expect(res.status).toBe(404);
  });

  it("盤點日早於切換日時拒絕", async () => {
    const account = await cashAccountWith(1000, "2026-10-10");

    const res = await count(account.id, { actualAmount: 1000, date: "2026-10-09" });

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("BEFORE_OPENING_DATE");
  });

  it.each([
    [{ actualAmount: -1 }],
    [{ actualAmount: 1.5 }],
    [{ actualAmount: "100" }],
    [{ actualAmount: 100, date: "2026-02-30" }],
    [{ actualAmount: 100, dryRun: "yes" }],
  ])("不合格的請求被拒絕：%j", async (body) => {
    const account = await newCashAccount();

    const res = await count(account.id, body);

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
  });

  it("錢包空了也能盤點（實際金額 0）", async () => {
    const account = await cashAccountWith(300);

    const res = await count(account.id, { actualAmount: 0 });

    expect(res.status).toBe(201);
    expect(await balance(account.id)).toBe(0);
  });
});

describe("修改和刪除現金盤點", () => {
  const send = (method: string, path: string, body: unknown) =>
    api(path, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  const recount = (txId: string, body: Record<string, unknown>) =>
    send("PUT", `/transactions/${txId}/cash-count`, { source: "web", ...body });
  const get = async (txId: string): Promise<any> => (await api(`/transactions/${txId}`)).json();

  /** 期初餘額 1000 的現金帳戶，在 date 盤點出 actualAmount。 */
  async function counted(actualAmount: number, date: string) {
    const account = await cashAccountWith(1000);
    const res = await count(account.id, { actualAmount, date });
    expect(res.status).toBe(201);
    const { transactionId } = (await res.json()) as any;
    return { account, txId: transactionId as string };
  }

  it("改實際金額：差額依盤點日的帳上餘額（不含這筆）重算，餘額等於新的實際金額", async () => {
    const before = await monthlyExpense("2026-11");
    const { account, txId } = await counted(900, "2026-11-05");

    const res = await recount(txId, { actualAmount: 950, date: "2026-11-05", version: 1 });

    expect(res.status).toBe(200);
    expect(await res.json()).toMatchObject({ bookBalance: 1000, difference: 50, homeDifference: 50, transactionId: txId });
    expect(await balance(account.id)).toBe(950);
    expect(await monthlyExpense("2026-11")).toBe(before + 50);
    expect(await get(txId)).toMatchObject({ amount: 50, actualAmount: 950, version: 2 });
  });

  it("dryRun 只回傳帳上餘額和新的差額，不寫入", async () => {
    const { account, txId } = await counted(900, "2026-11-06");

    const res = await recount(txId, { actualAmount: 1200, date: "2026-11-06", version: 1, dryRun: true });

    expect(res.status).toBe(200);
    expect(await res.json()).toMatchObject({ bookBalance: 1000, difference: -200 });
    expect(await balance(account.id)).toBe(900);
    expect(await get(txId)).toMatchObject({ actualAmount: 900, version: 1 });
  });

  it("改盤點日：差額依新日期的帳上餘額重算，月份彙總跟著搬", async () => {
    const { account, txId } = await counted(900, "2026-11-07");
    await record({ paymentAccountId: account.id, amount: 300, date: "2026-12-02" });
    const [nov, dec] = [await monthlyExpense("2026-11"), await monthlyExpense("2026-12")];

    const res = await recount(txId, { actualAmount: 900, date: "2026-12-03", version: 1 });

    // 12/3 的帳上餘額是 1000 − 300，錢包比帳上多 200。
    expect(await res.json()).toMatchObject({ bookBalance: 700, difference: -200 });
    expect(await monthlyExpense("2026-11")).toBe(nov - 100);
    expect(await monthlyExpense("2026-12")).toBe(dec - 200);
    expect(await balance(account.id)).toBe(900);
  });

  it("盤點日改到切換日之前時拒絕", async () => {
    const { txId } = await counted(900, "2026-11-08");

    const res = await recount(txId, { actualAmount: 900, date: "2026-09-30", version: 1 });

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("BEFORE_OPENING_DATE");
  });

  it("重算出的差額是 0 時刪除這筆盤點", async () => {
    const before = await monthlyExpense("2026-11");
    const { account, txId } = await counted(900, "2026-11-09");

    const res = await recount(txId, { actualAmount: 1000, date: "2026-11-09", version: 1 });

    expect(res.status).toBe(200);
    expect(await res.json()).toMatchObject({ bookBalance: 1000, difference: 0, transactionId: null });
    expect((await api(`/transactions/${txId}`)).status).toBe(404);
    expect(await balance(account.id)).toBe(1000);
    expect(await monthlyExpense("2026-11")).toBe(before);
  });

  it("刪除盤點後，帳戶餘額和月支出回到沒有盤點的狀態", async () => {
    const before = await monthlyExpense("2026-11");
    const { account, txId } = await counted(900, "2026-11-10");

    const res = await send("DELETE", `/transactions/${txId}`, { version: 1, source: "web" });

    expect(res.status).toBe(200);
    expect(await balance(account.id)).toBe(1000);
    expect(await monthlyExpense("2026-11")).toBe(before);
  });

  it("版本不符時回 409", async () => {
    const { txId } = await counted(900, "2026-11-11");
    expect((await recount(txId, { actualAmount: 950, date: "2026-11-11", version: 1 })).status).toBe(200);

    const res = await recount(txId, { actualAmount: 980, date: "2026-11-11", version: 1 });

    expect(res.status).toBe(409);
    expect(await errorCode(res)).toBe("VERSION_CONFLICT");
  });

  it("修改留下稽核紀錄", async () => {
    const { txId } = await counted(900, "2026-11-12");

    await recount(txId, { actualAmount: 950, date: "2026-11-12", version: 1 });

    const { results } = await env.DB.prepare(
      "SELECT field, old_value, new_value FROM audit_log WHERE tx_id = ? AND reason = '修改' ORDER BY field",
    )
      .bind(txId)
      .all();
    expect(results).toEqual([
      { field: "actualAmount", old_value: "900", new_value: "950" },
      { field: "amount", old_value: "100", new_value: "50" },
    ]);
  });

  it("不能用一般交易的 PATCH 修改盤點", async () => {
    const { txId } = await counted(900, "2026-11-13");

    const res = await send("PATCH", `/transactions/${txId}`, { version: 1, amount: 50 });

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("NOT_EDITABLE");
  });

  it("不是盤點的交易不能用盤點的方式修改", async () => {
    const account = await cashAccountWith(1000);
    const tx = expense({ categoryId: lunchId, paymentAccountId: account.id, paymentMethod: "cash", date: "2026-11-14" });
    expect((await postJson("/transactions", tx)).status).toBe(201);

    const res = await recount(tx.id, { actualAmount: 900, date: "2026-11-14", version: 1 });

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("NOT_CASH_COUNT");
  });

  it("找不到交易時回 404", async () => {
    const res = await recount(crypto.randomUUID(), { actualAmount: 900, date: "2026-11-15", version: 1 });

    expect(res.status).toBe(404);
  });
});
