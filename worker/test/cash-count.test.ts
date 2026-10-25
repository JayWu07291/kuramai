import { beforeAll, describe, expect, it } from "vitest";
import { api, bootstrap, expense, postJson } from "./helpers";

let lunchId: number;
beforeAll(async () => {
  lunchId = (await bootstrap()).category("午餐").id;
});

const errorCode = async (res: Response) => ((await res.json()) as any).error.code;

/** 每個測試用自己新增的現金帳戶，餘額才不會被其他測試記的交易影響。 */
async function newCashAccount(): Promise<any> {
  const res = await postJson("/accounts", { name: `測試現金 ${crypto.randomUUID().slice(0, 8)}`, isCash: true });
  expect(res.status).toBe(201);
  return res.json();
}

async function balanceOf(id: number): Promise<number> {
  const body: any = await (await api("/accounts/balances")).json();
  return body.accounts.find((a: any) => a.id === id).balance;
}

const monthlyExpense = async (month: string) => ((await (await api(`/summary?month=${month}`)).json()) as any).expense;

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
    expect(await balanceOf(account.id)).toBe(1000);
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
    expect(await balanceOf(account.id)).toBe(900);
  });

  it("錢包比帳上多 50 元：記一筆 −50 的支出，月支出減少 50", async () => {
    const account = await cashAccountWith(1000);
    const before = await monthlyExpense("2026-10");

    const res = await count(account.id, { actualAmount: 1050 });

    expect(res.status).toBe(201);
    expect(await res.json()).toMatchObject({ bookBalance: 1000, difference: -50 });
    expect(await monthlyExpense("2026-10")).toBe(before - 50);
    expect(await balanceOf(account.id)).toBe(1050);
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
    expect(await balanceOf(account.id)).toBe(1500);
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

  it("盤點的交易不出現在交易列表", async () => {
    const account = await cashAccountWith(1000);
    const res = await count(account.id, { actualAmount: 990, date: "2026-10-21" });
    const { transactionId } = (await res.json()) as any;

    const list: any = await (await api("/transactions?month=2026-10")).json();

    expect(list.transactions.map((t: any) => t.id)).not.toContain(transactionId);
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
    expect(await balanceOf(account.id)).toBe(0);
  });
});
