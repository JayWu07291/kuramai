import { env } from "cloudflare:test";
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { type FxSource, setFxSource } from "../src/fx";
import { api, balanceOf, bootstrap, errorCode, expense, income, newAccount, postJson, summaryOf, transfer } from "./helpers";

// 市場匯率固定 0.2134，換匯成本都刻意和它不同，才分得出用的是哪一個。failing 時抓不到匯率。
let failing = false;
const fakeSource: FxSource = async (currency) => {
  if (failing) throw new Error("匯率服務掛了");
  if (currency === "JPY") return 0.2134;
  if (currency === "USD") return 32.48;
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

const send = (method: string, path: string, body: unknown) =>
  api(path, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

const jpyCash = () => newAccount({ isCash: true, currency: "JPY" });
const monthlyExpense = async (month: string): Promise<number> => (await summaryOf(month)).expense;

/** 從一個新的台幣銀行帳戶換外幣：付出 twd 台幣、換到 jpy 日圓。 */
async function exchange(to: number, twd: number, jpy: number, date: string, from?: number): Promise<any> {
  const tx = transfer({ fromAccountId: from ?? (await newAccount()).id, toAccountId: to, amount: twd, toAmount: jpy, date });
  const res = await postJson("/transactions", tx);
  expect(res.status).toBe(201);
  return res.json();
}

/** 用外幣現金付一筆午餐。 */
async function pay(account: number, jpy: number, date: string): Promise<any> {
  const res = await postJson(
    "/transactions",
    expense({ categoryId: lunchId, paymentAccountId: account, paymentMethod: "cash", currency: "JPY", amount: jpy, date }),
  );
  expect(res.status).toBe(201);
  return res.json();
}

const get = async (id: string): Promise<any> => (await api(`/transactions/${id}`)).json();

async function auditOf(txId: string) {
  const { results } = await env.DB.prepare("SELECT field, old_value, new_value, reason FROM audit_log WHERE tx_id = ? ORDER BY id")
    .bind(txId)
    .all();
  return results;
}

describe("外幣現金帳戶", () => {
  it("可以建立外幣現金帳戶，原幣餘額從 0 開始", async () => {
    const account = await jpyCash();

    expect(account).toMatchObject({ currency: "JPY", isCash: true, balance: 0, foreign: { amount: 0, rate: null } });
  });

  it("台幣帳戶沒有原幣餘額", async () => {
    expect(await newAccount()).toMatchObject({ currency: "TWD", foreign: null });
  });

  it("外幣帳戶只能是現金帳戶", async () => {
    const res = await postJson("/accounts", { name: `日圓存款 ${crypto.randomUUID()}`, isCash: false, currency: "JPY" });

    expect(res.status).toBe(400);
  });

  it("付款帳戶的幣別建立後不能修改", async () => {
    const account = await jpyCash();

    const res = await send("PATCH", `/accounts/${account.id}`, { currency: "USD" });

    expect(res.status).toBe(400);
    expect((await balanceOf(account.id)).currency).toBe("JPY");
  });

  it("外幣帳戶的期初餘額同時給原幣金額和台幣成本", async () => {
    const account = await jpyCash();

    const res = await send("PUT", `/accounts/${account.id}/opening-balance`, {
      amount: 2900, origAmount: 10000, date: "2027-01-01", source: "web",
    });

    expect(res.status).toBe(200);
    expect(await res.json()).toMatchObject({ balance: 2900, foreign: { amount: 10000, rate: 0.29 } });
  });

  it("外幣帳戶的期初餘額沒給原幣金額時拒絕；台幣帳戶不能給原幣金額", async () => {
    const jpy = await jpyCash();
    const twd = await newAccount();

    const missing = await send("PUT", `/accounts/${jpy.id}/opening-balance`, { amount: 2900, date: "2027-01-01" });
    const extra = await send("PUT", `/accounts/${twd.id}/opening-balance`, { amount: 2900, origAmount: 1, date: "2027-01-01" });

    expect(missing.status).toBe(400);
    expect(extra.status).toBe(400);
  });
});

describe("兌換", () => {
  it("台幣帳戶 −實付台幣，外幣帳戶 +同樣的台幣金額，原幣金額記換到的外幣", async () => {
    const jpy = await jpyCash();
    const post = await newAccount();
    const before = await monthlyExpense("2027-02");

    const body = await exchange(jpy.id, 14500, 50000, "2027-02-01", post.id);

    expect(body).toMatchObject({
      kind: "transfer",
      amount: 14500,
      exchange: { from: { currency: "TWD", amount: 14500 }, to: { currency: "JPY", amount: 50000 }, rate: 0.29 },
    });
    expect(await balanceOf(jpy.id)).toMatchObject({ balance: 14500, foreign: { amount: 50000, rate: 0.29 } });
    expect((await balanceOf(post.id)).balance).toBe(-14500);
    expect(await monthlyExpense("2027-02")).toBe(before);
  });

  it("換兩次、匯率不同時，換匯成本是加權平均", async () => {
    const jpy = await jpyCash();

    await exchange(jpy.id, 14500, 50000, "2027-02-02");
    await exchange(jpy.id, 8100, 30000, "2027-02-03");

    // (14500 + 8100) ÷ (50000 + 30000)
    expect(await balanceOf(jpy.id)).toMatchObject({ balance: 22600, foreign: { amount: 80000, rate: 0.2825 } });
  });

  it("幣別不同時必須帶換到的金額；幣別相同時不能帶", async () => {
    const jpy = await jpyCash();
    const a = await newAccount();
    const b = await newAccount();

    const missing = await postJson("/transactions", transfer({ fromAccountId: a.id, toAccountId: jpy.id, amount: 14500 }));
    const extra = await postJson("/transactions", transfer({ fromAccountId: a.id, toAccountId: b.id, amount: 100, toAmount: 100 }));

    expect(missing.status).toBe(400);
    expect(extra.status).toBe(400);
  });

  it("兩個外幣帳戶之間不能直接兌換", async () => {
    const jpy = await jpyCash();
    const usd = await newAccount({ isCash: true, currency: "USD" });

    const res = await postJson("/transactions", transfer({ fromAccountId: jpy.id, toAccountId: usd.id, amount: 1000, toAmount: 7 }));

    expect(res.status).toBe(400);
  });

  it("把剩下的外幣換回台幣：外幣帳戶歸零，和換匯成本的差額記成匯兌損益，計入月支出", async () => {
    const jpy = await jpyCash();
    const post = await newAccount();
    await exchange(jpy.id, 14500, 50000, "2027-03-01");
    await pay(jpy.id, 40000, "2027-03-02");
    const before = await monthlyExpense("2027-03");

    // 剩下 10000 日圓的成本是 2900，只換回 2700。
    const res = await postJson(
      "/transactions",
      transfer({ fromAccountId: jpy.id, toAccountId: post.id, amount: 10000, toAmount: 2700, date: "2027-03-03" }),
    );

    expect(res.status).toBe(201);
    expect(await res.json()).toMatchObject({
      amount: 2700,
      exchange: { from: { currency: "JPY", amount: 10000 }, to: { currency: "TWD", amount: 2700 }, rate: 0.27 },
    });
    expect(await balanceOf(jpy.id)).toMatchObject({ balance: 0, foreign: { amount: 0, rate: null } });
    expect((await balanceOf(post.id)).balance).toBe(2700);
    expect(await monthlyExpense("2027-03")).toBe(before + 200);
  });
});

describe("用外幣現金付錢", () => {
  it("台幣金額 = 原幣金額 × 換匯成本，不標成估算", async () => {
    const jpy = await jpyCash();
    await exchange(jpy.id, 14500, 50000, "2027-04-01");
    const before = await monthlyExpense("2027-04");

    const body = await pay(jpy.id, 1000, "2027-04-02");

    expect(body).toMatchObject({ amount: 290, isEstimate: false, foreign: { currency: "JPY", amount: 1000, rate: 0.29 } });
    expect(await monthlyExpense("2027-04")).toBe(before + 290);
    expect(await balanceOf(jpy.id)).toMatchObject({ balance: 14210, foreign: { amount: 49000, rate: 0.29 } });
  });

  it("幣別鎖定成帳戶的幣別", async () => {
    const jpy = await jpyCash();

    const res = await postJson(
      "/transactions",
      expense({ categoryId: lunchId, paymentAccountId: jpy.id, paymentMethod: "cash", amount: 100 }),
    );

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("CURRENCY_LOCKED");
  });

  it("外幣帳戶不能記收入", async () => {
    const jpy = await jpyCash();

    const res = await postJson(
      "/transactions",
      income({ categoryId: accounts.incomeCategory("薪資").id, paymentAccountId: jpy.id, currency: "JPY", amount: 1000 }),
    );

    expect(res.status).toBe(400);
  });

  it("沒有換匯紀錄時改用交易日的市場匯率，並標成估算", async () => {
    const jpy = await jpyCash();

    const body = await pay(jpy.id, 1000, "2027-04-03");

    // 1000 × 0.2134
    expect(body).toMatchObject({ amount: 213, isEstimate: true, foreign: { amount: 1000, rate: 0.2134 } });
  });

  it("市場匯率抓不到時台幣金額先空著，之後讀取時補算", async () => {
    const jpy = await jpyCash();
    failing = true;
    const body = await pay(jpy.id, 1000, "2027-04-08");
    failing = false;
    await env.DB.exec("DELETE FROM fx_failures");

    expect(body).toMatchObject({ amount: null, isEstimate: true, foreign: { amount: 1000, rate: null } });
    expect(await get(body.id)).toMatchObject({ amount: 213, isEstimate: true, foreign: { rate: 0.2134 } });
    expect(await balanceOf(jpy.id)).toMatchObject({ balance: -213, foreign: { amount: -1000 } });
  });

  it("原幣餘額不夠時改用市場匯率，並標成估算", async () => {
    const jpy = await jpyCash();
    await exchange(jpy.id, 290, 1000, "2027-04-04");

    const body = await pay(jpy.id, 2000, "2027-04-05");

    expect(body).toMatchObject({ amount: 427, isEstimate: true });
  });

  it("剛好用完時台幣成本也歸零，不留進位的零頭", async () => {
    const jpy = await jpyCash();
    await exchange(jpy.id, 1000, 3333, "2027-04-06");

    await pay(jpy.id, 1111, "2027-04-07");
    await pay(jpy.id, 1111, "2027-04-07");
    await pay(jpy.id, 1111, "2027-04-07");

    expect(await balanceOf(jpy.id)).toMatchObject({ balance: 0, foreign: { amount: 0 } });
  });

  it("用交易日之前的換匯成本：之後才換的匯不影響", async () => {
    const jpy = await jpyCash();
    await exchange(jpy.id, 14500, 50000, "2027-05-01");
    await exchange(jpy.id, 8100, 30000, "2027-05-10");

    const body = await pay(jpy.id, 1000, "2027-05-05");

    expect(body).toMatchObject({ amount: 290, isEstimate: false });
  });

  it("同一天依建立時間排序", async () => {
    const jpy = await jpyCash();
    await exchange(jpy.id, 14500, 50000, "2027-05-11");
    const first = await pay(jpy.id, 1000, "2027-05-12");
    await exchange(jpy.id, 8100, 30000, "2027-05-12");

    const second = await pay(jpy.id, 1000, "2027-05-12");

    expect(first.amount).toBe(290);
    // (14210 + 8100) ÷ 79000 × 1000 = 282.4…
    expect(second.amount).toBe(282);
  });
});

describe("GET /api/accounts/:id/fx-cost", () => {
  it("回傳交易日之前的原幣餘額和換匯成本", async () => {
    const jpy = await jpyCash();
    await exchange(jpy.id, 14500, 50000, "2027-10-01");
    await pay(jpy.id, 1000, "2027-10-02");
    await exchange(jpy.id, 8100, 30000, "2027-10-05");

    const before: any = await (await api(`/accounts/${jpy.id}/fx-cost?date=2027-10-01`)).json();
    const between: any = await (await api(`/accounts/${jpy.id}/fx-cost?date=2027-10-03`)).json();

    expect(before).toMatchObject({ currency: "JPY", balance: 50000, rate: 0.29 });
    expect(between).toMatchObject({ balance: 49000, rate: 0.29 });
  });

  it("編輯交易時不算它自己", async () => {
    const jpy = await jpyCash();
    await exchange(jpy.id, 14500, 50000, "2027-10-06");
    const payment = await pay(jpy.id, 1000, "2027-10-07");

    const body: any = await (await api(`/accounts/${jpy.id}/fx-cost?date=2027-10-07&tx=${payment.id}`)).json();

    expect(body).toMatchObject({ balance: 50000, rate: 0.29 });
  });

  it("還沒換匯時沒有換匯成本", async () => {
    const jpy = await jpyCash();

    expect(await (await api(`/accounts/${jpy.id}/fx-cost?date=2027-10-08`)).json()).toMatchObject({ balance: 0, rate: null });
  });

  it("台幣帳戶沒有換匯成本", async () => {
    const twd = await newAccount();

    expect((await api(`/accounts/${twd.id}/fx-cost?date=2027-10-08`)).status).toBe(400);
  });
});

describe("切換日", () => {
  it("外幣現金付款的交易日不能早於帳戶的切換日（切換日之前的交易不算換匯成本）", async () => {
    const jpy = await jpyCash();
    await send("PUT", `/accounts/${jpy.id}/opening-balance`, { amount: 2900, origAmount: 10000, date: "2027-11-10", source: "web" });

    const res = await postJson(
      "/transactions",
      expense({ categoryId: lunchId, paymentAccountId: jpy.id, paymentMethod: "cash", currency: "JPY", amount: 100, date: "2027-11-01" }),
    );

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("BEFORE_OPENING_DATE");
  });

  it("換匯成本重算只改了估算標記時也寫稽核紀錄", async () => {
    const jpy = await jpyCash();
    // 1000 日圓換 213 台幣，換匯成本剛好等於市場匯率 0.213，付款金額不變、只有估算標記變。
    const payment = await pay(jpy.id, 1000, "2027-11-12");
    expect(payment).toMatchObject({ amount: 213, isEstimate: true });

    await exchange(jpy.id, 213, 1000, "2027-11-11");

    expect(await get(payment.id)).toMatchObject({ amount: 213, isEstimate: false });
    expect(await auditOf(payment.id)).toContainEqual({ field: "isEstimate", old_value: "true", new_value: "false", reason: "換匯成本重算" });
  });
});

describe("換匯成本重算", () => {
  it("修改較早的兌換後，之後的付款重新計算，月份彙總和稽核紀錄也跟著改", async () => {
    const jpy = await jpyCash();
    const ex = await exchange(jpy.id, 14500, 50000, "2027-06-01");
    const payment = await pay(jpy.id, 1000, "2027-06-05");
    const before = await monthlyExpense("2027-06");

    const res = await send("PATCH", `/transactions/${ex.id}`, { version: ex.version, amount: 15000 });

    expect(res.status).toBe(200);
    expect(await get(payment.id)).toMatchObject({ amount: 300, isEstimate: false, foreign: { rate: 0.3 } });
    expect(await monthlyExpense("2027-06")).toBe(before + 10);
    expect(await auditOf(payment.id)).toContainEqual({ field: "homeAmount", old_value: "290", new_value: "300", reason: "換匯成本重算" });
  });

  it("刪除較早的兌換後，之後的付款改用市場匯率並標成估算", async () => {
    const jpy = await jpyCash();
    const ex = await exchange(jpy.id, 14500, 50000, "2027-06-06");
    const payment = await pay(jpy.id, 1000, "2027-06-07");
    const before = await monthlyExpense("2027-06");

    const res = await send("DELETE", `/transactions/${ex.id}`, { version: ex.version });

    expect(res.status).toBe(200);
    expect(await get(payment.id)).toMatchObject({ amount: 213, isEstimate: true });
    expect(await monthlyExpense("2027-06")).toBe(before - 77);
    expect(await auditOf(payment.id)).toContainEqual({ field: "homeAmount", old_value: "290", new_value: "213", reason: "換匯成本重算" });
  });

  it("補記一筆更早的兌換後，原本用市場匯率估算的付款改用換匯成本", async () => {
    const jpy = await jpyCash();
    const payment = await pay(jpy.id, 1000, "2027-07-05");
    expect(payment.isEstimate).toBe(true);

    await exchange(jpy.id, 14500, 50000, "2027-07-01");

    expect(await get(payment.id)).toMatchObject({ amount: 290, isEstimate: false });
  });

  it("刪除較早的付款後，之後的付款依新的換匯成本重算", async () => {
    const jpy = await jpyCash();
    await exchange(jpy.id, 1000, 3000, "2027-07-06");
    const first = await pay(jpy.id, 1000, "2027-07-07");
    await exchange(jpy.id, 2000, 2000, "2027-07-08");
    const second = await pay(jpy.id, 1000, "2027-07-09");
    // 剩下 2000 日圓、成本 667，加上 2000 日圓、成本 2000：(667 + 2000) ÷ 4000 × 1000
    expect(second.amount).toBe(667);

    await send("DELETE", `/transactions/${first.id}`, { version: first.version });

    // (1000 + 2000) ÷ 5000 × 1000
    expect((await get(second.id)).amount).toBe(600);
  });

  it("把付款改到更晚的交易日，也照新的順序重算", async () => {
    const jpy = await jpyCash();
    await exchange(jpy.id, 1000, 1000, "2027-08-01");
    const payment = await pay(jpy.id, 1000, "2027-08-02");
    await exchange(jpy.id, 4000, 2000, "2027-08-03");

    const res = await send("PATCH", `/transactions/${payment.id}`, { version: payment.version, date: "2027-08-04" });

    // (1000 + 4000) ÷ 3000 × 1000
    expect(await res.json()).toMatchObject({ amount: 1667, isEstimate: false });
  });
});

describe("外幣現金帳戶的現金盤點", () => {
  it("差額依換匯成本換算成台幣，計入月支出", async () => {
    const jpy = await jpyCash();
    await exchange(jpy.id, 14500, 50000, "2027-09-01");
    const before = await monthlyExpense("2027-09");

    const res = await postJson(`/accounts/${jpy.id}/cash-count`, { actualAmount: 49000, date: "2027-09-02", source: "web" });

    expect(res.status).toBe(201);
    expect(await res.json()).toMatchObject({ bookBalance: 50000, difference: 1000, homeDifference: 290 });
    expect(await monthlyExpense("2027-09")).toBe(before + 290);
    expect(await balanceOf(jpy.id)).toMatchObject({ balance: 14210, foreign: { amount: 49000, rate: 0.29 } });
  });

  it("dryRun 也回傳換算後的台幣差額", async () => {
    const jpy = await jpyCash();
    await exchange(jpy.id, 14500, 50000, "2027-09-03");

    const res = await postJson(`/accounts/${jpy.id}/cash-count`, {
      actualAmount: 50500, date: "2027-09-04", dryRun: true, source: "web",
    });

    expect(await res.json()).toMatchObject({ bookBalance: 50000, difference: -500, homeDifference: -145, transactionId: null });
  });

  it("盤點之後的付款依盤點後的換匯成本重算", async () => {
    const jpy = await jpyCash();
    await exchange(jpy.id, 1000, 1000, "2027-09-05");
    await exchange(jpy.id, 4000, 1000, "2027-09-06");
    const payment = await pay(jpy.id, 1500, "2027-09-07");
    expect(payment).toMatchObject({ amount: 3750, isEstimate: false });

    // 盤點時只剩 1000 日圓，之後付的 1500 日圓不夠，改用市場匯率。
    await postJson(`/accounts/${jpy.id}/cash-count`, { actualAmount: 1000, date: "2027-09-06", source: "web" });

    // 1500 × 0.2134
    expect(await get(payment.id)).toMatchObject({ amount: 320, isEstimate: true });
  });
});
