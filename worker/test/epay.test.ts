import { env } from "cloudflare:test";
import { afterAll, beforeAll, beforeEach, describe, expect, it } from "vitest";
import { type FxSource, setFxSource } from "../src/fx";
import { api, bootstrap, errorCode, expense, newAccount, postingsOf, postJson, summaryOf, transfer } from "./helpers";

// 市場匯率固定 0.2134；App 顯示的實際台幣金額刻意和它算出的估算金額不同，才分得出用的是哪一個。
let failing = false;
const fakeSource: FxSource = async (currency) => {
  if (failing) throw new Error("匯率服務掛了");
  if (currency === "JPY") return 0.2134;
  throw new Error(`沒有 ${currency} 的匯率`);
};

let accounts: Awaited<ReturnType<typeof bootstrap>>;
let lunchId: number;
let restore: FxSource;
beforeAll(async () => {
  restore = setFxSource(fakeSource);
  accounts = await bootstrap();
  lunchId = accounts.category("午餐").id;
});
afterAll(() => setFxSource(restore));
beforeEach(async () => {
  failing = false;
  await env.DB.exec("DELETE FROM fx_failures");
});

const send = (method: string, id: string, body: unknown) =>
  api(`/transactions/${id}`, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

const get = async (id: string): Promise<any> => (await api(`/transactions/${id}`)).json();

/** 從一個新的台幣銀行帳戶用電子支付付 1,000 JPY，App 顯示扣了 220 台幣。 */
async function payJpy(overrides: Record<string, unknown> = {}) {
  const account = await newAccount();
  const tx = expense({
    categoryId: lunchId,
    paymentAccountId: account.id,
    paymentMethod: "epay",
    currency: "JPY",
    amount: 1000,
    homeAmount: 220,
    ...overrides,
  });
  const res = await postJson("/transactions", tx);
  return { res, tx, account, body: (await res.json()) as any };
}

describe("電子支付的付款方式規則", () => {
  it("銀行帳戶可以用電子支付付台幣", async () => {
    const account = await newAccount();
    const tx = expense({ categoryId: lunchId, paymentAccountId: account.id, paymentMethod: "epay", amount: 150 });

    const res = await postJson("/transactions", tx);

    expect(res.status).toBe(201);
    expect(await res.json()).toMatchObject({ paymentMethod: "epay", amount: 150, foreign: null, homeAmount: null });
  });

  it("現金帳戶不能用電子支付", async () => {
    const tx = expense({ categoryId: lunchId, paymentAccountId: accounts.paymentAccount("現金").id, paymentMethod: "epay" });

    const res = await postJson("/transactions", tx);

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("INVALID_PAYMENT_METHOD");
    expect(await postingsOf(tx.id)).toEqual([]);
  });
});

describe("從台幣帳戶用電子支付付外幣", () => {
  it("照實記原幣和台幣金額，匯率是台幣 ÷ 原幣，不是估算", async () => {
    const { res, tx, account, body } = await payJpy();

    expect(res.status).toBe(201);
    expect(body).toMatchObject({
      amount: 220,
      isEstimate: false,
      homeAmount: 220,
      foreign: { currency: "JPY", amount: 1000, rate: 0.22 },
      paymentMethod: "epay",
    });
    expect(await postingsOf(tx.id)).toEqual([
      { account_id: lunchId, amount: 220 },
      { account_id: account.id, amount: -220 },
    ]);
  });

  it("實際台幣金額計入月支出", async () => {
    const before = (await summaryOf("2026-09")).expense;

    await payJpy({ date: "2026-09-12" });

    expect((await summaryOf("2026-09")).expense).toBe(before + 220);
  });

  it("抓不到匯率時照樣記實際金額，之後讀取也不會被估算補算改掉", async () => {
    failing = true;
    const { body } = await payJpy({ date: "2026-09-13" });
    failing = false;
    await env.DB.exec("DELETE FROM fx_failures");

    expect(body).toMatchObject({ amount: 220, isEstimate: false });
    expect(await get(body.id)).toMatchObject({ amount: 220, isEstimate: false, foreign: { rate: 0.22 } });
  });

  it("沒帶實際台幣金額被拒絕", async () => {
    const { res, body } = await payJpy({ homeAmount: undefined });

    expect(res.status).toBe(400);
    expect(body.error.code).toBe("VALIDATION_ERROR");
  });

  it.each([
    ["小數", 220.5],
    ["0", 0],
  ])("實際台幣金額是%s時被拒絕", async (_label, homeAmount) => {
    const { res, body } = await payJpy({ homeAmount });

    expect(res.status).toBe(400);
    expect(body.error.code).toBe("VALIDATION_ERROR");
  });

  it.each([
    ["刷卡付外幣", { paymentMethod: "card" }],
    ["電子支付付台幣", { currency: "TWD", amount: 220 }],
  ])("%s不能帶實際台幣金額", async (_label, overrides) => {
    const { res, body } = await payJpy(overrides);

    expect(res.status).toBe(400);
    expect(body.error.code).toBe("VALIDATION_ERROR");
  });

  it("轉帳不能帶實際台幣金額", async () => {
    const tx = transfer({ fromAccountId: (await newAccount()).id, toAccountId: (await newAccount()).id, homeAmount: 100 });

    const res = await postJson("/transactions", tx);

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
  });
});

describe("刷卡和轉帳付外幣仍然是估算金額", () => {
  it.each(["card", "transfer"])("%s 付 1,000 JPY 依交易日匯率估算", async (paymentMethod) => {
    const { res, body } = await payJpy({ paymentMethod, homeAmount: undefined });

    expect(res.status).toBe(201);
    expect(body).toMatchObject({ amount: 213, isEstimate: true, homeAmount: null, foreign: { rate: 0.2134 } });
  });
});

describe("修改電子支付付外幣的交易", () => {
  it("只改品項時沿用實際台幣金額", async () => {
    const { body } = await payJpy();

    const res = await send("PATCH", body.id, { version: body.version, item: "一蘭拉麵" });

    expect(res.status).toBe(200);
    expect(await res.json()).toMatchObject({ item: "一蘭拉麵", amount: 220, homeAmount: 220, isEstimate: false });
  });

  it("改實際台幣金額時匯率跟著改，月支出跟著調整", async () => {
    const { body } = await payJpy({ date: "2026-08-03" });
    const before = (await summaryOf("2026-08")).expense;

    const res = await send("PATCH", body.id, { version: body.version, amount: 2000, homeAmount: 430 });

    expect(await res.json()).toMatchObject({ amount: 430, homeAmount: 430, foreign: { amount: 2000, rate: 0.215 } });
    expect((await summaryOf("2026-08")).expense).toBe(before + 210);
  });

  it("改成刷卡時不再沿用實際台幣金額，改回估算", async () => {
    const { body } = await payJpy();

    const res = await send("PATCH", body.id, { version: body.version, paymentMethod: "card" });

    expect(await res.json()).toMatchObject({ amount: 213, isEstimate: true, homeAmount: null, paymentMethod: "card" });
  });

  it("刷卡改成電子支付時要帶實際台幣金額", async () => {
    const { body } = await payJpy({ paymentMethod: "card", homeAmount: undefined });

    const missing = await send("PATCH", body.id, { version: body.version, paymentMethod: "epay" });
    expect(missing.status).toBe(400);

    const res = await send("PATCH", body.id, { version: body.version, paymentMethod: "epay", homeAmount: 225 });
    expect(await res.json()).toMatchObject({ amount: 225, isEstimate: false, homeAmount: 225 });
  });

  it("稽核紀錄記下實際台幣金額的修改", async () => {
    const { body } = await payJpy();

    await send("PATCH", body.id, { version: body.version, homeAmount: 230 });

    const { results } = await env.DB.prepare("SELECT field, old_value, new_value FROM audit_log WHERE tx_id = ? AND reason = '修改'")
      .bind(body.id)
      .all();
    expect(results).toEqual([{ field: "homeAmount", old_value: "220", new_value: "230" }]);
  });
});

describe("從外幣銀行帳戶用電子支付付款", () => {
  /** 外幣銀行帳戶（外幣活存）：API 還不能建立，先把外幣現金帳戶改成銀行帳戶。 */
  async function jpyBank(): Promise<number> {
    const account = await newAccount({ isCash: true, currency: "JPY" });
    await env.DB.prepare("UPDATE accounts SET is_cash = 0 WHERE id = ?").bind(account.id).run();
    return account.id;
  }

  beforeEach(async () => {
    // 同幣別的外幣帳戶共用換匯成本，先把其他測試留在日圓帳戶上的交易標成刪除。
    await env.DB.prepare(
      `UPDATE transactions SET deleted_at = ?1
       WHERE deleted_at IS NULL AND id IN (
         SELECT p.tx_id FROM postings p JOIN accounts a ON a.id = p.account_id WHERE a.type = 'asset' AND a.currency != 'TWD'
       )`,
    )
      .bind(new Date().toISOString())
      .run();
  });

  it("依換匯成本計算台幣金額，不是估算", async () => {
    const bank = await jpyBank();
    const exchanged = await postJson(
      "/transactions",
      transfer({ fromAccountId: (await newAccount()).id, toAccountId: bank, amount: 2100, toAmount: 10000, date: "2026-10-01" }),
    );
    expect(exchanged.status).toBe(201);

    const res = await postJson(
      "/transactions",
      expense({ categoryId: lunchId, paymentAccountId: bank, paymentMethod: "epay", currency: "JPY", amount: 1000 }),
    );

    expect(res.status).toBe(201);
    expect(await res.json()).toMatchObject({ amount: 210, isEstimate: false, homeAmount: null, foreign: { rate: 0.21 } });
  });

  it("不能帶實際台幣金額", async () => {
    const bank = await jpyBank();

    const res = await postJson(
      "/transactions",
      expense({ categoryId: lunchId, paymentAccountId: bank, paymentMethod: "epay", currency: "JPY", amount: 1000, homeAmount: 210 }),
    );

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
  });
});
