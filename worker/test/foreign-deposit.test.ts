import { env } from "cloudflare:test";
import { afterAll, beforeAll, beforeEach, describe, expect, it } from "vitest";
import { type FxSource, setFxSource } from "../src/fx";
import { api, balanceOf, bootstrap, errorCode, expense, newAccount, postJson, summaryOf, transfer } from "./helpers";

// 外幣存款帳戶（例如玉山的日圓活存）：和外幣現金共用同一套換匯成本，但它是銀行帳戶，
// 可以刷卡、轉帳或電子支付，沒有現金盤點。市場匯率固定 0.2134，換匯成本刻意和它不同。
const fakeSource: FxSource = async (currency) => {
  if (currency === "JPY") return 0.2134;
  throw new Error(`沒有 ${currency} 的匯率`);
};

let lunchId: number;
let restore: FxSource;
beforeAll(async () => {
  restore = setFxSource(fakeSource);
  lunchId = (await bootstrap()).category("午餐").id;
});
afterAll(() => setFxSource(restore));

// 同一個幣別的外幣帳戶共用一個換匯成本：每個測試開始前把外幣帳戶上的交易都標成刪除，換匯成本從零算起。
beforeEach(async () => {
  await env.DB.prepare(
    `UPDATE transactions SET deleted_at = ?1
     WHERE deleted_at IS NULL AND id IN (
       SELECT p.tx_id FROM postings p JOIN accounts a ON a.id = p.account_id WHERE a.type = 'asset' AND a.currency != 'TWD'
     )`,
  )
    .bind(new Date().toISOString())
    .run();
});

const jpyDeposit = () => newAccount({ isCash: false, currency: "JPY" });
const jpyCash = () => newAccount({ isCash: true, currency: "JPY" });
const monthlyExpense = async (month: string): Promise<number> => (await summaryOf(month)).expense;

async function created(body: unknown): Promise<any> {
  const res = await postJson("/transactions", body);
  expect(res.status).toBe(201);
  return res.json();
}

/** 從台幣帳戶結購日圓存入外幣存款帳戶：付出 twd 台幣、換到 jpy 日圓。 */
const exchange = (from: number, to: number, twd: number, jpy: number, date: string) =>
  created(transfer({ fromAccountId: from, toAccountId: to, amount: twd, toAmount: jpy, date }));

describe("新增外幣存款帳戶", () => {
  it("銀行帳戶也可以選外幣，圖示是銀行", async () => {
    const account = await jpyDeposit();

    expect(account).toMatchObject({
      currency: "JPY",
      isCash: false,
      icon: "landmark",
      balance: 0,
      foreign: { amount: 0, rate: null },
    });
  });

  it("幣別建立後不能修改", async () => {
    const account = await jpyDeposit();

    const res = await api(`/accounts/${account.id}`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ currency: "USD" }),
    });

    expect(res.status).toBe(400);
    expect((await balanceOf(account.id)).currency).toBe("JPY");
  });

  it("期初餘額同時給原幣金額和台幣成本", async () => {
    const account = await jpyDeposit();

    const res = await api(`/accounts/${account.id}/opening-balance`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ amount: 2900, origAmount: 10000, date: "2029-01-01", source: "web" }),
    });

    expect(res.status).toBe(200);
    expect(await res.json()).toMatchObject({ balance: 2900, foreign: { amount: 10000, rate: 0.29 } });
  });
});

describe("錢怎麼進出外幣存款帳戶", () => {
  it("結購日圓、領 30,000 日圓到現金（JPY）後，兩個帳戶的換匯成本是同一個", async () => {
    const twd = await newAccount();
    const deposit = await jpyDeposit();
    const cash = await jpyCash();
    await exchange(twd.id, deposit.id, 14500, 50000, "2029-02-01");

    const moved = await created(transfer({ fromAccountId: deposit.id, toAccountId: cash.id, amount: 30000, date: "2029-02-02" }));

    expect(moved).toMatchObject({ exchange: null, amount: 8700, foreign: { currency: "JPY", amount: 30000, rate: 0.29 } });
    expect(await balanceOf(deposit.id)).toMatchObject({ balance: 5800, foreign: { amount: 20000, rate: 0.29 } });
    expect(await balanceOf(cash.id)).toMatchObject({ balance: 8700, foreign: { amount: 30000, rate: 0.29 } });
  });

  it("用電子支付付款：台幣金額 = 原幣 × 這筆交易之前的換匯成本，不標成估算", async () => {
    const deposit = await jpyDeposit();
    await exchange((await newAccount()).id, deposit.id, 14500, 50000, "2029-03-01");
    // 之後才結購的匯率比較高，不影響之前的付款。
    await exchange((await newAccount()).id, deposit.id, 3100, 10000, "2029-03-05");
    const before = await monthlyExpense("2029-03");

    const body = await created(
      expense({ categoryId: lunchId, paymentAccountId: deposit.id, paymentMethod: "epay", currency: "JPY", amount: 1000, date: "2029-03-02" }),
    );

    expect(body).toMatchObject({
      paymentMethod: "epay",
      amount: 290,
      isEstimate: false,
      homeAmount: null,
      foreign: { currency: "JPY", amount: 1000, rate: 0.29 },
    });
    expect(await monthlyExpense("2029-03")).toBe(before + 290);
  });

  it.each(["card", "transfer"])("也可以用 %s 付款，依換匯成本計算", async (method) => {
    const deposit = await jpyDeposit();
    await exchange((await newAccount()).id, deposit.id, 14500, 50000, "2029-04-01");

    const body = await created(
      expense({ categoryId: lunchId, paymentAccountId: deposit.id, paymentMethod: method, currency: "JPY", amount: 1000, date: "2029-04-02" }),
    );

    expect(body).toMatchObject({ paymentMethod: method, amount: 290, isEstimate: false });
  });

  it("不能用現金付款，幣別鎖定成帳戶的幣別，電子支付不能帶實際台幣金額", async () => {
    const deposit = await jpyDeposit();
    await exchange((await newAccount()).id, deposit.id, 14500, 50000, "2029-05-01");
    const pay = (overrides: Record<string, unknown>) =>
      postJson("/transactions", expense({ categoryId: lunchId, paymentAccountId: deposit.id, currency: "JPY", amount: 1000, ...overrides }));

    const cash = await pay({ paymentMethod: "cash" });
    const twd = await pay({ paymentMethod: "epay", currency: "TWD" });
    const home = await pay({ paymentMethod: "epay", homeAmount: 220 });

    expect(await errorCode(cash)).toBe("INVALID_PAYMENT_METHOD");
    expect(await errorCode(twd)).toBe("CURRENCY_LOCKED");
    expect(home.status).toBe(400);
  });

  it("剩下的外幣換回台幣後，原幣餘額和台幣成本歸零，差額記成匯兌損益", async () => {
    const twd = await newAccount();
    const deposit = await jpyDeposit();
    await exchange(twd.id, deposit.id, 14500, 50000, "2029-06-01");
    await created(
      expense({ categoryId: lunchId, paymentAccountId: deposit.id, paymentMethod: "epay", currency: "JPY", amount: 40000, date: "2029-06-02" }),
    );
    const before = await monthlyExpense("2029-06");

    // 剩下 10000 日圓的成本是 2900，只換回 2700。
    await exchange(deposit.id, twd.id, 10000, 2700, "2029-06-03");

    expect(await balanceOf(deposit.id)).toMatchObject({ balance: 0, foreign: { amount: 0, rate: null } });
    expect(await monthlyExpense("2029-06")).toBe(before + 200);
  });
});

describe("現金盤點", () => {
  it("外幣存款帳戶沒有現金盤點", async () => {
    const deposit = await jpyDeposit();
    await exchange((await newAccount()).id, deposit.id, 14500, 50000, "2029-07-01");

    const res = await postJson(`/accounts/${deposit.id}/cash-count`, { actualAmount: 49000, date: "2029-07-02", source: "web" });

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("NOT_CASH_ACCOUNT");
  });
});
