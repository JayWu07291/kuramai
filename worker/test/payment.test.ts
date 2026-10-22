import { env } from "cloudflare:test";
import { beforeAll, describe, expect, it } from "vitest";
import { api, bootstrap, expense, income, postJson } from "./helpers";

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

const fetchBootstrap = async (): Promise<any> => (await api("/bootstrap")).json();

describe("付款帳戶和付款方式", () => {
  it("bootstrap 標出哪個付款帳戶是現金帳戶", async () => {
    const body = await fetchBootstrap();

    expect(body.paymentAccounts.map((a: any) => [a.name, a.isCash])).toEqual([
      ["現金", true], ["郵局", false], ["玉山綜存", false], ["玉山交割", false],
    ]);
  });

  it("支出的分錄扣選定的付款帳戶，交易上存了付款方式", async () => {
    const lunch = accounts.category("午餐");
    const esun = accounts.paymentAccount("玉山綜存");
    const tx = expense({ categoryId: lunch.id, amount: 177, paymentAccountId: esun.id, paymentMethod: "card" });

    const res = await postJson("/transactions", tx);

    expect(res.status).toBe(201);
    expect(await res.json()).toMatchObject({
      paymentAccount: { id: esun.id, name: "玉山綜存" },
      paymentMethod: "card",
    });
    expect(await postingsOf(tx.id)).toEqual([
      { account_id: lunch.id, amount: 177 },
      { account_id: esun.id, amount: -177 },
    ]);
  });

  it("收入存入選定的付款帳戶，沒有付款方式", async () => {
    const salary = accounts.incomeCategory("薪資");
    const post = accounts.paymentAccount("郵局");
    const tx = income({ categoryId: salary.id, paymentAccountId: post.id });

    const res = await postJson("/transactions", tx);

    expect(res.status).toBe(201);
    expect(await res.json()).toMatchObject({ paymentAccount: { id: post.id }, paymentMethod: null });
    expect(await postingsOf(tx.id)).toContainEqual({ account_id: post.id, amount: 30000 });
  });

  it.each([
    ["現金帳戶＋刷卡", "現金", "card"],
    ["現金帳戶＋轉帳", "現金", "transfer"],
    ["銀行帳戶＋現金", "郵局", "cash"],
  ])("%s的組合回 400，也不會留下交易", async (_label, account, paymentMethod) => {
    const tx = expense({
      categoryId: accounts.category("午餐").id,
      paymentAccountId: accounts.paymentAccount(account).id,
      paymentMethod,
    });

    const res = await postJson("/transactions", tx);

    expect(res.status).toBe(400);
    expect(((await res.json()) as any).error.code).toBe("INVALID_PAYMENT_METHOD");
    expect(await postingsOf(tx.id)).toEqual([]);
  });

  it.each([
    ["ATM 不是付款方式", { paymentMethod: "atm" }],
    ["付款帳戶 id 不是整數", { paymentAccountId: "郵局" }],
  ])("%s，請求被拒絕", async (_label, overrides) => {
    const res = await postJson("/transactions", expense({ categoryId: accounts.category("午餐").id, ...overrides }));

    expect(res.status).toBe(400);
    expect(((await res.json()) as any).error.code).toBe("VALIDATION_ERROR");
  });

  it.each([
    ["不存在的帳戶", () => 99999],
    ["支出小類", () => accounts.category("午餐").id],
  ])("付款帳戶是%s時被拒絕", async (_label, id) => {
    const res = await postJson(
      "/transactions",
      expense({ categoryId: accounts.category("午餐").id, paymentAccountId: id(), paymentMethod: "cash" }),
    );

    expect(res.status).toBe(400);
    expect(((await res.json()) as any).error.code).toBe("INVALID_PAYMENT_ACCOUNT");
  });

  it("收入帶了付款方式會被拒絕", async () => {
    const res = await postJson(
      "/transactions",
      income({ categoryId: accounts.incomeCategory("薪資").id, paymentMethod: "transfer" }),
    );

    expect(res.status).toBe(400);
  });

  it("沒帶付款方式時，用帳戶允許的第一個：現金帳戶是現金，銀行帳戶是刷卡", async () => {
    const lunch = accounts.category("午餐").id;
    const cash = await postJson("/transactions", expense({ categoryId: lunch, paymentAccountId: accounts.paymentAccount("現金").id }));
    const bank = await postJson("/transactions", expense({ categoryId: lunch, paymentAccountId: accounts.paymentAccount("郵局").id }));

    expect(((await cash.json()) as any).paymentMethod).toBe("cash");
    expect(((await bank.json()) as any).paymentMethod).toBe("card");
  });
});

describe("全域上次使用的付款帳戶和付款方式", () => {
  it("bootstrap 的預設值是上一筆支出用的付款帳戶和付款方式", async () => {
    const esun = accounts.paymentAccount("玉山綜存");
    await postJson(
      "/transactions",
      expense({ categoryId: accounts.category("晚餐").id, paymentAccountId: esun.id, paymentMethod: "transfer" }),
    );

    expect((await fetchBootstrap()).paymentDefaults.expense).toEqual({ accountId: esun.id, method: "transfer" });
  });

  it("交易日比較早的補記也算上次使用：看的是建立時間，不是交易日", async () => {
    const post = accounts.paymentAccount("郵局");
    await postJson(
      "/transactions",
      expense({ categoryId: accounts.category("早餐").id, date: "2020-01-01", paymentAccountId: post.id, paymentMethod: "card" }),
    );

    expect((await fetchBootstrap()).paymentDefaults.expense).toEqual({ accountId: post.id, method: "card" });
  });

  it("收入不影響支出的預設值；收入的預設帳戶是上一筆收入存入的帳戶", async () => {
    const before = (await fetchBootstrap()).paymentDefaults.expense;
    const settlement = accounts.paymentAccount("玉山交割");
    await postJson("/transactions", income({ categoryId: accounts.incomeCategory("股利").id, paymentAccountId: settlement.id }));

    const after = (await fetchBootstrap()).paymentDefaults;

    expect(after.expense).toEqual(before);
    expect(after.income).toEqual({ accountId: settlement.id });
  });

  it("沒帶付款帳戶時，記在全域上次使用的付款帳戶", async () => {
    const esun = accounts.paymentAccount("玉山綜存");
    await postJson(
      "/transactions",
      expense({ categoryId: accounts.category("午餐").id, paymentAccountId: esun.id, paymentMethod: "card" }),
    );

    const res = await postJson("/transactions", expense({ categoryId: accounts.category("午餐").id }));

    expect(await res.json()).toMatchObject({ paymentAccount: { id: esun.id }, paymentMethod: "card" });
  });

  it("上次用的帳戶封存後，預設值改回第一個付款帳戶", async () => {
    const settlement = accounts.paymentAccount("玉山交割");
    await postJson(
      "/transactions",
      expense({ categoryId: accounts.category("午餐").id, paymentAccountId: settlement.id, paymentMethod: "card" }),
    );
    await env.DB.prepare("UPDATE accounts SET archived_at = '2026-10-22' WHERE id = ?").bind(settlement.id).run();

    try {
      const body = await fetchBootstrap();
      expect(body.paymentAccounts.map((a: any) => a.name)).not.toContain("玉山交割");
      expect(body.paymentDefaults.expense).toEqual({ accountId: accounts.paymentAccount("現金").id, method: "cash" });
    } finally {
      await env.DB.prepare("UPDATE accounts SET archived_at = NULL WHERE id = ?").bind(settlement.id).run();
    }
  });

  it("封存的付款帳戶不能記帳", async () => {
    const settlement = accounts.paymentAccount("玉山交割");
    await env.DB.prepare("UPDATE accounts SET archived_at = '2026-10-22' WHERE id = ?").bind(settlement.id).run();

    try {
      const res = await postJson(
        "/transactions",
        expense({ categoryId: accounts.category("午餐").id, paymentAccountId: settlement.id, paymentMethod: "card" }),
      );
      expect(res.status).toBe(400);
    } finally {
      await env.DB.prepare("UPDATE accounts SET archived_at = NULL WHERE id = ?").bind(settlement.id).run();
    }
  });
});
