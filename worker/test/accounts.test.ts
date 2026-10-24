import { beforeAll, describe, expect, it } from "vitest";
import { api, bootstrap, expense, income, postJson, transfer } from "./helpers";

let accounts: Awaited<ReturnType<typeof bootstrap>>;
beforeAll(async () => {
  accounts = await bootstrap();
});

const sendJson = (method: "PUT" | "PATCH", path: string, body: unknown) =>
  api(path, {
    method,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });

const errorCode = async (res: Response) => ((await res.json()) as any).error.code;

/** 每個測試用自己新增的付款帳戶，餘額才不會被其他測試記的交易影響。 */
async function newAccount(overrides: Record<string, unknown> = {}): Promise<any> {
  const res = await postJson("/accounts", { name: `測試帳戶 ${crypto.randomUUID().slice(0, 8)}`, ...overrides });
  expect(res.status).toBe(201);
  return res.json();
}

async function balanceOf(id: number): Promise<any> {
  const body: any = await (await api("/accounts/balances")).json();
  const found = body.accounts.find((a: any) => a.id === id);
  if (!found) throw new Error(`餘額裡沒有帳戶 ${id}`);
  return found;
}

const setOpening = (id: number, amount: number, date: string) =>
  sendJson("PUT", `/accounts/${id}/opening-balance`, { amount, date, source: "web" });

const bootstrapAccounts = async () => ((await (await api("/bootstrap")).json()) as any).paymentAccounts;
const summaryOf = async (month: string) => (await api(`/summary?month=${month}`)).json() as Promise<any>;

async function record(tx: Record<string, unknown>) {
  const res = await postJson("/transactions", tx);
  expect(res.status).toBe(201);
}

describe("POST /api/accounts", () => {
  it("新增的付款帳戶馬上出現在 bootstrap 的可選清單，排在最後", async () => {
    const account = await newAccount({ name: "  台新 Richart  " });

    expect(account).toMatchObject({ name: "台新 Richart", currency: "TWD", isCash: false, archived: false, balance: 0 });
    const list = await bootstrapAccounts();
    expect(list.at(-1)).toMatchObject({ id: account.id, name: "台新 Richart", isCash: false });
  });

  it("可以新增現金帳戶", async () => {
    const account = await newAccount({ isCash: true });

    expect(account).toMatchObject({ isCash: true, currency: "TWD" });
  });

  it("新增的付款帳戶可以拿來記帳", async () => {
    const account = await newAccount();

    await record(expense({ categoryId: accounts.category("午餐").id, paymentAccountId: account.id, paymentMethod: "card" }));

    expect((await balanceOf(account.id)).balance).toBe(-120);
  });

  it.each([
    [{ name: "" }, "VALIDATION_ERROR"],
    [{ name: "   " }, "VALIDATION_ERROR"],
    [{ name: "超".repeat(31) }, "VALIDATION_ERROR"],
    // 外幣帳戶要記原幣餘額和換匯成本，在外幣現金的 ticket 做。
    [{ name: "外幣", currency: "JPY" }, "VALIDATION_ERROR"],
    [{ name: "現金帳戶", isCash: "yes" }, "VALIDATION_ERROR"],
  ])("%j 被拒絕", async (body, code) => {
    const res = await postJson("/accounts", body);

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe(code);
  });

  it("和其他付款帳戶同名時被拒絕", async () => {
    const res = await postJson("/accounts", { name: "郵局" });

    expect(res.status).toBe(409);
    expect(await errorCode(res)).toBe("DUPLICATE_ACCOUNT_NAME");
  });
});

describe("PATCH /api/accounts/:id", () => {
  it("改名後 bootstrap 和舊交易都用新名字", async () => {
    const account = await newAccount();
    const tx = expense({ categoryId: accounts.category("午餐").id, paymentAccountId: account.id, paymentMethod: "card" });
    await record(tx);

    const res = await sendJson("PATCH", `/accounts/${account.id}`, { name: "改過的名字" });

    expect(res.status).toBe(200);
    expect(((await res.json()) as any).name).toBe("改過的名字");
    expect((await bootstrapAccounts()).find((a: any) => a.id === account.id).name).toBe("改過的名字");
    const stored: any = await (await api(`/transactions/${tx.id}`)).json();
    expect(stored.paymentAccount.name).toBe("改過的名字");
  });

  it("封存的付款帳戶不出現在 bootstrap 的可選清單，舊交易照常顯示", async () => {
    const account = await newAccount();
    const tx = expense({
      categoryId: accounts.category("午餐").id, paymentAccountId: account.id, paymentMethod: "card", date: "2023-03-14",
    });
    await record(tx);

    const res = await sendJson("PATCH", `/accounts/${account.id}`, { archived: true });

    expect(res.status).toBe(200);
    expect(((await res.json()) as any).archived).toBe(true);
    expect((await bootstrapAccounts()).map((a: any) => a.id)).not.toContain(account.id);
    const month: any = await (await api("/transactions?month=2023-03")).json();
    expect(month.transactions.find((t: any) => t.id === tx.id).paymentAccount.id).toBe(account.id);
    // 帳戶頁仍列出封存的帳戶，才能取消封存。
    expect((await balanceOf(account.id)).archived).toBe(true);
  });

  it("封存的付款帳戶不能再拿來記帳", async () => {
    const account = await newAccount();
    await sendJson("PATCH", `/accounts/${account.id}`, { archived: true });

    const res = await postJson(
      "/transactions",
      expense({ categoryId: accounts.category("午餐").id, paymentAccountId: account.id, paymentMethod: "card" }),
    );

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("INVALID_PAYMENT_ACCOUNT");
  });

  it("封存的付款帳戶上的舊交易仍然可以修改", async () => {
    const account = await newAccount();
    const other = await newAccount();
    const tx = expense({ categoryId: accounts.category("午餐").id, paymentAccountId: account.id, paymentMethod: "card" });
    const move = transfer({ fromAccountId: account.id, toAccountId: other.id });
    await record(tx);
    await record(move);
    await sendJson("PATCH", `/accounts/${account.id}`, { archived: true });

    const edited = await sendJson("PATCH", `/transactions/${tx.id}`, { version: 1, note: "補上備註" });
    const editedMove = await sendJson("PATCH", `/transactions/${move.id}`, { version: 1, amount: 2000 });

    expect(edited.status).toBe(200);
    expect(((await edited.json()) as any).paymentAccount.id).toBe(account.id);
    expect(editedMove.status).toBe(200);
  });

  it("修改舊交易時不能改成另一個封存的付款帳戶", async () => {
    const account = await newAccount();
    const archived = await newAccount();
    const tx = expense({ categoryId: accounts.category("午餐").id, paymentAccountId: account.id, paymentMethod: "card" });
    await record(tx);
    await sendJson("PATCH", `/accounts/${archived.id}`, { archived: true });

    const res = await sendJson("PATCH", `/transactions/${tx.id}`, { version: 1, paymentAccountId: archived.id });

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("INVALID_PAYMENT_ACCOUNT");
  });

  it("取消封存後又出現在 bootstrap", async () => {
    const account = await newAccount();
    await sendJson("PATCH", `/accounts/${account.id}`, { archived: true });

    await sendJson("PATCH", `/accounts/${account.id}`, { archived: false });

    expect((await bootstrapAccounts()).map((a: any) => a.id)).toContain(account.id);
  });

  it("改成和其他付款帳戶同名時被拒絕", async () => {
    const account = await newAccount();

    const res = await sendJson("PATCH", `/accounts/${account.id}`, { name: "現金" });

    expect(res.status).toBe(409);
    expect(await errorCode(res)).toBe("DUPLICATE_ACCOUNT_NAME");
  });

  it("不是付款帳戶也不是支出小類時回傳 404", async () => {
    const res = await sendJson("PATCH", `/accounts/${accounts.incomeCategory("薪資").id}`, { name: "薪資二" });

    expect(res.status).toBe(404);
  });
});

describe("GET /api/accounts/balances", () => {
  it("沒設期初餘額時，餘額是所有分錄的加總", async () => {
    const account = await newAccount();
    const other = await newAccount();
    await record(income({ categoryId: accounts.incomeCategory("薪資").id, paymentAccountId: account.id, amount: 30000 }));
    await record(expense({ categoryId: accounts.category("午餐").id, paymentAccountId: account.id, paymentMethod: "card" }));
    await record(transfer({ fromAccountId: account.id, toAccountId: other.id, amount: 5000 }));

    expect(await balanceOf(account.id)).toMatchObject({ balance: 24880, openingBalance: null });
    expect((await balanceOf(other.id)).balance).toBe(5000);
  });

  it("刪掉的交易不算進餘額", async () => {
    const account = await newAccount();
    const tx = expense({ categoryId: accounts.category("午餐").id, paymentAccountId: account.id, paymentMethod: "card" });
    await record(tx);

    await api(`/transactions/${tx.id}`, {
      method: "DELETE",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ version: 1 }),
    });

    expect((await balanceOf(account.id)).balance).toBe(0);
  });
});

describe("PUT /api/accounts/:id/opening-balance", () => {
  it("餘額等於期初餘額加上切換日當天和之後的分錄，切換日之前的不算", async () => {
    const account = await newAccount();
    const lunch = accounts.category("午餐").id;
    await record(expense({ categoryId: lunch, paymentAccountId: account.id, paymentMethod: "card", date: "2026-08-31", amount: 999 }));
    await record(expense({ categoryId: lunch, paymentAccountId: account.id, paymentMethod: "card", date: "2026-09-01", amount: 100 }));
    await record(expense({ categoryId: lunch, paymentAccountId: account.id, paymentMethod: "card", date: "2026-09-15", amount: 50 }));

    const res = await setOpening(account.id, 10000, "2026-09-01");

    expect(res.status).toBe(200);
    expect(await res.json()).toMatchObject({
      id: account.id, balance: 9850, openingBalance: { amount: 10000, date: "2026-09-01" },
    });
    expect(await balanceOf(account.id)).toMatchObject({ balance: 9850, openingBalance: { amount: 10000, date: "2026-09-01" } });
  });

  it("再設定一次是修改同一筆，不會重複計算", async () => {
    const account = await newAccount();
    await setOpening(account.id, 10000, "2026-09-01");

    await setOpening(account.id, 7000, "2026-10-01");

    expect(await balanceOf(account.id)).toMatchObject({ balance: 7000, openingBalance: { amount: 7000, date: "2026-10-01" } });
  });

  it("同時第一次設定期初餘額，也只會有一筆", async () => {
    const account = await newAccount();

    const results = await Promise.all([setOpening(account.id, 1000, "2026-09-01"), setOpening(account.id, 2000, "2026-09-01")]);

    expect(results.map((r) => r.status)).toEqual([200, 200]);
    const { accounts: list }: any = await (await api("/accounts/balances")).json();
    const rows = list.filter((a: any) => a.id === account.id);
    expect(rows).toHaveLength(1);
    expect([1000, 2000]).toContain(rows[0].balance);
  });

  it("期初餘額可以是 0 或負數", async () => {
    const account = await newAccount();

    await setOpening(account.id, -500, "2026-09-01");
    expect((await balanceOf(account.id)).balance).toBe(-500);

    await setOpening(account.id, 0, "2026-09-01");
    expect(await balanceOf(account.id)).toMatchObject({ balance: 0, openingBalance: { amount: 0 } });
  });

  it("期初餘額不影響月支出和月收入，也不出現在交易列表", async () => {
    const account = await newAccount();
    const before = await summaryOf("2022-05");

    await setOpening(account.id, 50000, "2022-05-01");

    expect(await summaryOf("2022-05")).toEqual(before);
    const month: any = await (await api("/transactions?month=2022-05")).json();
    expect(month.transactions).toEqual([]);
  });

  it("期初餘額不會變成記帳頁的預設付款帳戶", async () => {
    const before: any = (await (await api("/bootstrap")).json() as any).paymentDefaults;
    const account = await newAccount();

    await setOpening(account.id, 1000, "2026-09-01");

    expect(((await (await api("/bootstrap")).json()) as any).paymentDefaults).toEqual(before);
  });

  it.each([
    [{ amount: 1.5, date: "2026-09-01" }],
    [{ amount: "100", date: "2026-09-01" }],
    [{ amount: 100, date: "2026-02-30" }],
    [{ amount: 100 }],
  ])("%j 被拒絕", async (body) => {
    const account = await newAccount();

    const res = await sendJson("PUT", `/accounts/${account.id}/opening-balance`, body);

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
  });

  it("不是付款帳戶時回傳 404", async () => {
    const res = await setOpening(accounts.category("午餐").id, 100, "2026-09-01");

    expect(res.status).toBe(404);
  });
});
