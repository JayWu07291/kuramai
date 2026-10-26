import { env } from "cloudflare:test";
import { afterAll, beforeAll, beforeEach, describe, expect, it } from "vitest";
import { type FxSource, setFxSource } from "../src/fx";
import { api, balanceOf, bootstrap, errorCode, income, newAccount, postJson, summaryOf, transfer } from "./helpers";

// 外幣收入（例如在日本申請的退稅以日圓退回，測試借用「薪資」小類）：存進外幣帳戶依換匯成本換算，存進台幣銀行帳戶是估算金額。
// 市場匯率固定 0.2134，換匯成本刻意和它不同。
const fakeSource: FxSource = async (currency) => {
  if (currency === "JPY") return 0.2134;
  throw new Error(`沒有 ${currency} 的匯率`);
};

let incomeCategoryId: number;
let restore: FxSource;
beforeAll(async () => {
  restore = setFxSource(fakeSource);
  incomeCategoryId = (await bootstrap()).incomeCategory("薪資").id;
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

const send = (method: string, path: string, body: unknown) =>
  api(path, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
const get = async (id: string): Promise<any> => (await api(`/transactions/${id}`)).json();
const monthlyIncome = async (month: string): Promise<number> => (await summaryOf(month)).income;

async function created(body: unknown): Promise<any> {
  const res = await postJson("/transactions", body);
  expect(res.status).toBe(201);
  return res.json();
}

/** 從一個新的台幣銀行帳戶換日圓：付出 twd 台幣、換到 jpy 日圓。 */
const exchange = async (to: number, twd: number, jpy: number, date: string) =>
  created(transfer({ fromAccountId: (await newAccount()).id, toAccountId: to, amount: twd, toAmount: jpy, date }));

/** 一筆日圓的退稅收入。 */
const refund = (account: number, jpy: number, date: string) =>
  created(income({ item: "退稅", categoryId: incomeCategoryId, paymentAccountId: account, currency: "JPY", amount: jpy, date }));

describe.each([
  ["外幣存款", false],
  ["外幣現金", true],
])("存進%s帳戶", (_name, isCash) => {
  const jpyAccount = () => newAccount({ isCash, currency: "JPY" });

  it("台幣金額 = 原幣 × 當下的換匯成本，換匯成本不變，計入月收入", async () => {
    const account = await jpyAccount();
    await exchange(account.id, 14500, 50000, "2030-01-01");
    const before = await monthlyIncome("2030-01");

    const body = await refund(account.id, 1000, "2030-01-02");

    expect(body).toMatchObject({ kind: "income", amount: 290, isEstimate: false, foreign: { currency: "JPY", amount: 1000, rate: 0.29 } });
    expect(await balanceOf(account.id)).toMatchObject({ balance: 14790, foreign: { amount: 51000, rate: 0.29 } });
    expect(await monthlyIncome("2030-01")).toBe(before + 290);
  });

  it("還沒有換匯成本時用交易日匯率估算，標成估算", async () => {
    const account = await jpyAccount();

    const body = await refund(account.id, 1000, "2030-02-01");

    // 1000 × 0.2134
    expect(body).toMatchObject({ amount: 213, isEstimate: true, foreign: { amount: 1000, rate: 0.2134 } });
  });

  it("幣別鎖定成帳戶的幣別", async () => {
    const account = await jpyAccount();

    const res = await postJson("/transactions", income({ categoryId: incomeCategoryId, paymentAccountId: account.id, amount: 1000 }));

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("CURRENCY_LOCKED");
  });
});

describe("外幣收入跟著換匯成本重算", () => {
  const jpyDeposit = () => newAccount({ isCash: false, currency: "JPY" });

  it("修改較早的兌換後，之後的外幣收入重新計算，月收入跟著改", async () => {
    const account = await jpyDeposit();
    const ex = await exchange(account.id, 14500, 50000, "2030-03-01");
    const tx = await refund(account.id, 1000, "2030-03-02");
    const before = await monthlyIncome("2030-03");

    const res = await send("PATCH", `/transactions/${ex.id}`, { version: ex.version, amount: 15000 });

    expect(res.status).toBe(200);
    expect(await get(tx.id)).toMatchObject({ amount: 300, isEstimate: false, foreign: { rate: 0.3 } });
    expect(await monthlyIncome("2030-03")).toBe(before + 10);
  });

  it("刪除較早的兌換後，之後的外幣收入改用市場匯率並標成估算", async () => {
    const account = await jpyDeposit();
    const ex = await exchange(account.id, 14500, 50000, "2030-04-01");
    const tx = await refund(account.id, 1000, "2030-04-02");
    const before = await monthlyIncome("2030-04");

    const res = await send("DELETE", `/transactions/${ex.id}`, { version: ex.version });

    expect(res.status).toBe(200);
    expect(await get(tx.id)).toMatchObject({ amount: 213, isEstimate: true });
    expect(await monthlyIncome("2030-04")).toBe(before - 77);
  });

  it("之後才補記較早的兌換，估算的外幣收入改依換匯成本計算", async () => {
    const account = await jpyDeposit();
    const tx = await refund(account.id, 1000, "2030-05-02");
    const before = await monthlyIncome("2030-05");

    await exchange(account.id, 14500, 50000, "2030-05-01");

    expect(await get(tx.id)).toMatchObject({ amount: 290, isEstimate: false });
    expect(await monthlyIncome("2030-05")).toBe(before + 77);
  });

  it("收入從外幣帳戶改存進台幣銀行帳戶後，改成估算，外幣帳戶的原幣餘額跟著扣回", async () => {
    const account = await jpyDeposit();
    const bank = await newAccount();
    await exchange(account.id, 14500, 50000, "2030-08-01");
    const tx = await refund(account.id, 1000, "2030-08-02");

    const res = await send("PATCH", `/transactions/${tx.id}`, { version: tx.version, paymentAccountId: bank.id });

    expect(res.status).toBe(200);
    expect(await res.json()).toMatchObject({ amount: 213, isEstimate: true, foreign: { currency: "JPY", amount: 1000 } });
    expect(await balanceOf(account.id)).toMatchObject({ balance: 14500, foreign: { amount: 50000 } });
    expect((await balanceOf(bank.id)).balance).toBe(213);
  });

  it("外幣收入讓之後的付款用的換匯成本不變", async () => {
    const account = await jpyDeposit();
    await exchange(account.id, 14500, 50000, "2030-06-01");
    await refund(account.id, 1000, "2030-06-02");

    const payment = await created({
      id: crypto.randomUUID(),
      kind: "expense",
      date: "2030-06-03",
      item: "拉麵",
      categoryId: (await bootstrap()).category("午餐").id,
      paymentAccountId: account.id,
      paymentMethod: "epay",
      currency: "JPY",
      amount: 1000,
      source: "web",
    });

    expect(payment).toMatchObject({ amount: 290, isEstimate: false });
  });
});

describe("存進台幣帳戶", () => {
  it("台幣銀行帳戶：輸入原幣金額，台幣金額依交易日匯率估算", async () => {
    const bank = await newAccount();
    const before = await monthlyIncome("2030-07");

    const body = await refund(bank.id, 1000, "2030-07-01");

    expect(body).toMatchObject({ amount: 213, isEstimate: true, homeAmount: null, foreign: { currency: "JPY", amount: 1000, rate: 0.2134 } });
    expect((await balanceOf(bank.id)).balance).toBe(213);
    expect(await monthlyIncome("2030-07")).toBe(before + 213);
  });

  it("台幣現金帳戶只能記台幣", async () => {
    const cash = await newAccount({ isCash: true });

    const res = await postJson(
      "/transactions",
      income({ categoryId: incomeCategoryId, paymentAccountId: cash.id, currency: "JPY", amount: 1000 }),
    );

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("FOREIGN_CURRENCY_NOT_ALLOWED");
  });
});
