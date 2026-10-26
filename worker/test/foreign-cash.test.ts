import { env } from "cloudflare:test";
import { afterAll, beforeAll, beforeEach, describe, expect, it } from "vitest";
import { type FxSource, setFxSource } from "../src/fx";
import { api, balanceOf, bootstrap, errorCode, expense, newAccount, postJson, summaryOf, transfer } from "./helpers";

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

// 同一個幣別的外幣帳戶共用一個換匯成本，前一個測試留下的日圓會算進下一個測試的帳戶。
// 每個測試開始前把外幣帳戶上的交易都標成刪除，換匯成本從零算起；月份彙總不動，測試都比前後的差。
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

  describe("交易帶著匯兌損益（#77）", () => {
    it("換少了是正的：記在匯兌損益的台幣金額", async () => {
      const jpy = await jpyCash();
      await exchange(jpy.id, 14500, 50000, "2027-03-04");

      const res = await postJson(
        "/transactions",
        transfer({ fromAccountId: jpy.id, toAccountId: (await newAccount()).id, amount: 10000, toAmount: 2800, date: "2027-03-05" }),
      );

      // 10000 日圓的成本是 2900，只換回 2800。
      expect(await res.json()).toMatchObject({ kind: "transfer", fxGainLoss: { amount: 100, category: { name: "匯兌損益" } } });
    });

    it("換多了是負的", async () => {
      const jpy = await jpyCash();
      await exchange(jpy.id, 14500, 50000, "2027-03-06");

      const res = await postJson(
        "/transactions",
        transfer({ fromAccountId: jpy.id, toAccountId: (await newAccount()).id, amount: 10000, toAmount: 3000, date: "2027-03-07" }),
      );

      expect(await res.json()).toMatchObject({ fxGainLoss: { amount: -100 } });
    });

    it("台幣換外幣、同幣別外幣帳戶之間的轉帳、台幣帳戶之間的轉帳都沒有匯兌損益", async () => {
      const jpy = await jpyCash();
      const other = await jpyCash();
      const intoJpy = await exchange(jpy.id, 14500, 50000, "2027-03-08");
      const moved = await postJson("/transactions", transfer({ fromAccountId: jpy.id, toAccountId: other.id, amount: 1000, date: "2027-03-09" }));
      const home = await postJson(
        "/transactions",
        transfer({ fromAccountId: (await newAccount()).id, toAccountId: (await newAccount()).id, amount: 500, date: "2027-03-09" }),
      );

      expect(intoJpy.fxGainLoss).toBeNull();
      expect(((await moved.json()) as any).fxGainLoss).toBeNull();
      expect(((await home.json()) as any).fxGainLoss).toBeNull();
    });

    it("前面的兌換改了、換匯成本重算後，匯兌損益跟著更新", async () => {
      const jpy = await jpyCash();
      const first = await exchange(jpy.id, 14500, 50000, "2027-03-10");
      const back: any = await (
        await postJson(
          "/transactions",
          transfer({ fromAccountId: jpy.id, toAccountId: (await newAccount()).id, amount: 10000, toAmount: 2800, date: "2027-03-11" }),
        )
      ).json();

      // 換匯成本從 0.29 改成 0.3：10000 日圓的成本變成 3000，只換回 2800。
      await send("PATCH", `/transactions/${first.id}`, { version: first.version, amount: 15000 });

      expect(await get(back.id)).toMatchObject({ fxGainLoss: { amount: 200 } });
    });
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

  it("改盤點的實際金額：差額依換匯成本重新換算", async () => {
    const jpy = await jpyCash();
    await exchange(jpy.id, 14500, 50000, "2027-09-08");
    const before = await monthlyExpense("2027-09");
    const counted: any = await (
      await postJson(`/accounts/${jpy.id}/cash-count`, { actualAmount: 49000, date: "2027-09-09", source: "web" })
    ).json();

    const res = await send("PUT", `/transactions/${counted.transactionId}/cash-count`, {
      actualAmount: 49500, date: "2027-09-09", version: 1, source: "web",
    });

    expect(await res.json()).toMatchObject({ bookBalance: 50000, difference: 500, homeDifference: 145 });
    expect(await monthlyExpense("2027-09")).toBe(before + 145);
    expect(await get(counted.transactionId)).toMatchObject({
      kind: "cash_count",
      amount: 145,
      foreign: { currency: "JPY", amount: 500, rate: 0.29 },
      actualAmount: 49500,
    });
  });

  it("刪除盤點後，之後的付款依換匯成本重算", async () => {
    const jpy = await jpyCash();
    await exchange(jpy.id, 1000, 1000, "2027-09-10");
    await exchange(jpy.id, 4000, 1000, "2027-09-11");
    const counted: any = await (
      await postJson(`/accounts/${jpy.id}/cash-count`, { actualAmount: 1000, date: "2027-09-11", source: "web" })
    ).json();
    const payment = await pay(jpy.id, 1500, "2027-09-12");
    expect(payment).toMatchObject({ isEstimate: true });

    const res = await send("DELETE", `/transactions/${counted.transactionId}`, { version: 1, source: "web" });

    expect(res.status).toBe(200);
    expect(await get(payment.id)).toMatchObject({ amount: 3750, isEstimate: false });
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

describe("同幣別的外幣帳戶", () => {
  /** 同幣別外幣帳戶之間的轉帳，amount 是原幣金額。 */
  async function move(from: number, to: number, jpy: number, date: string): Promise<any> {
    const res = await postJson("/transactions", transfer({ fromAccountId: from, toAccountId: to, amount: jpy, date }));
    expect(res.status).toBe(201);
    return res.json();
  }

  it("換匯、轉 30,000 日圓到另一個帳戶後，兩個帳戶付款都用同一個換匯成本，換匯成本不變", async () => {
    const deposit = await jpyCash();
    const cash = await jpyCash();
    await exchange(deposit.id, 14500, 50000, "2028-01-01");
    const before = await monthlyExpense("2028-01");

    const moved = await move(deposit.id, cash.id, 30000, "2028-01-02");

    expect(moved).toMatchObject({
      kind: "transfer",
      amount: 8700,
      exchange: null,
      foreign: { currency: "JPY", amount: 30000, rate: 0.29 },
    });
    expect(await monthlyExpense("2028-01")).toBe(before);
    expect(await balanceOf(deposit.id)).toMatchObject({ balance: 5800, foreign: { amount: 20000, rate: 0.29 } });
    expect(await balanceOf(cash.id)).toMatchObject({ balance: 8700, foreign: { amount: 30000, rate: 0.29 } });
    expect((await pay(deposit.id, 1000, "2028-01-03")).amount).toBe(290);
    expect((await pay(cash.id, 1000, "2028-01-03")).amount).toBe(290);
  });

  it("兩個帳戶各自換匯時合起來算一個加權平均，台幣成本 = 原幣餘額 × 換匯成本", async () => {
    const a = await jpyCash();
    const b = await jpyCash();

    await exchange(a.id, 14500, 50000, "2028-02-01");
    await exchange(b.id, 8100, 30000, "2028-02-02");

    // (14500 + 8100) ÷ (50000 + 30000)
    expect(await balanceOf(a.id)).toMatchObject({ balance: 14125, foreign: { amount: 50000, rate: 0.2825 } });
    expect(await balanceOf(b.id)).toMatchObject({ balance: 8475, foreign: { amount: 30000, rate: 0.2825 } });
    expect((await pay(a.id, 1000, "2028-02-03")).amount).toBe(283);
  });

  it("修改其中一個帳戶較早的兌換後，兩個帳戶之後的付款都重算，月份彙總和稽核紀錄也跟著改", async () => {
    const a = await jpyCash();
    const b = await jpyCash();
    const ex = await exchange(a.id, 14500, 50000, "2028-03-01");
    const moved = await move(a.id, b.id, 30000, "2028-03-02");
    const fromA = await pay(a.id, 1000, "2028-03-03");
    const fromB = await pay(b.id, 1000, "2028-03-03");
    const before = await monthlyExpense("2028-03");

    const res = await send("PATCH", `/transactions/${ex.id}`, { version: ex.version, amount: 15000 });

    expect(res.status).toBe(200);
    expect(await get(fromA.id)).toMatchObject({ amount: 300, isEstimate: false, foreign: { rate: 0.3 } });
    expect(await get(fromB.id)).toMatchObject({ amount: 300, isEstimate: false, foreign: { rate: 0.3 } });
    expect(await get(moved.id)).toMatchObject({ amount: 9000, foreign: { rate: 0.3 } });
    expect(await monthlyExpense("2028-03")).toBe(before + 20);
    expect(await auditOf(fromB.id)).toContainEqual({ field: "homeAmount", old_value: "290", new_value: "300", reason: "換匯成本重算" });
    expect(await balanceOf(b.id)).toMatchObject({ balance: 8700, foreign: { amount: 29000, rate: 0.3 } });
  });

  it("刪除其中一個帳戶較早的兌換後，另一個帳戶之後的付款也重算", async () => {
    const a = await jpyCash();
    const b = await jpyCash();
    await exchange(a.id, 14500, 50000, "2028-04-01");
    const ex = await exchange(a.id, 8100, 30000, "2028-04-02");
    await move(a.id, b.id, 30000, "2028-04-03");
    const fromB = await pay(b.id, 1000, "2028-04-04");
    expect(fromB.amount).toBe(283);
    const before = await monthlyExpense("2028-04");

    await send("DELETE", `/transactions/${ex.id}`, { version: ex.version });

    expect(await get(fromB.id)).toMatchObject({ amount: 290, isEstimate: false });
    expect(await monthlyExpense("2028-04")).toBe(before + 7);
    expect(await auditOf(fromB.id)).toContainEqual({ field: "homeAmount", old_value: "283", new_value: "290", reason: "換匯成本重算" });
  });

  it("同幣別的轉帳只有兩個帳戶的分錄，不產生匯兌損益", async () => {
    const a = await jpyCash();
    const b = await jpyCash();
    await exchange(a.id, 14500, 50000, "2028-05-01");

    const moved = await move(a.id, b.id, 10000, "2028-05-02");

    const { results } = await env.DB.prepare("SELECT account_id, amount, orig_amount FROM postings WHERE tx_id = ? ORDER BY amount DESC")
      .bind(moved.id)
      .all();
    expect(results).toEqual([
      { account_id: b.id, amount: 2900, orig_amount: 10000 },
      { account_id: a.id, amount: -2900, orig_amount: -10000 },
    ]);
  });

  it("同幣別的轉帳不能帶換到的金額；不同外幣之間仍然不能轉帳", async () => {
    const a = await jpyCash();
    const b = await jpyCash();
    const usd = await newAccount({ isCash: true, currency: "USD" });

    const extra = await postJson("/transactions", transfer({ fromAccountId: a.id, toAccountId: b.id, amount: 100, toAmount: 100 }));
    const cross = await postJson("/transactions", transfer({ fromAccountId: a.id, toAccountId: usd.id, amount: 100 }));

    expect(extra.status).toBe(400);
    expect(cross.status).toBe(400);
    expect(await errorCode(cross)).toBe("CURRENCY_MISMATCH");
  });

  it("外幣的轉帳金額可以有兩位小數", async () => {
    const a = await newAccount({ isCash: true, currency: "USD" });
    const b = await newAccount({ isCash: true, currency: "USD" });
    await exchange(a.id, 3250, 100, "2028-05-03");

    const moved = await postJson("/transactions", transfer({ fromAccountId: a.id, toAccountId: b.id, amount: 10.5, date: "2028-05-04" }));

    expect(moved.status).toBe(201);
    expect(await moved.json()).toMatchObject({ amount: 341, foreign: { currency: "USD", amount: 10.5, rate: 32.5 } });
    expect(await balanceOf(b.id)).toMatchObject({ foreign: { amount: 10.5, rate: 32.5 } });
  });

  it("修改和刪除同幣別的轉帳", async () => {
    const a = await jpyCash();
    const b = await jpyCash();
    await exchange(a.id, 14500, 50000, "2028-05-05");
    const moved = await move(a.id, b.id, 10000, "2028-05-06");

    const patched = await send("PATCH", `/transactions/${moved.id}`, { version: moved.version, amount: 20000 });
    expect(await patched.json()).toMatchObject({ amount: 5800, foreign: { amount: 20000 } });
    expect(await balanceOf(b.id)).toMatchObject({ foreign: { amount: 20000, rate: 0.29 } });

    await send("DELETE", `/transactions/${moved.id}`, { version: moved.version + 1 });
    expect(await balanceOf(a.id)).toMatchObject({ balance: 14500, foreign: { amount: 50000, rate: 0.29 } });
    expect(await balanceOf(b.id)).toMatchObject({ balance: 0, foreign: { amount: 0, rate: 0.29 } });
  });

  it("fx-cost 回傳這個幣別的換匯成本", async () => {
    const a = await jpyCash();
    const b = await jpyCash();
    await exchange(a.id, 14500, 50000, "2028-06-01");

    const body: any = await (await api(`/accounts/${b.id}/fx-cost?date=2028-06-02`)).json();

    expect(body).toMatchObject({ currency: "JPY", balance: 50000, rate: 0.29 });
  });

  it("現金盤點用這個幣別的換匯成本換算差額", async () => {
    const a = await jpyCash();
    const b = await jpyCash();
    await exchange(a.id, 14500, 50000, "2028-06-03");
    await move(a.id, b.id, 10000, "2028-06-04");

    const res = await postJson(`/accounts/${b.id}/cash-count`, { actualAmount: 9000, date: "2028-06-05", source: "web" });

    expect(await res.json()).toMatchObject({ bookBalance: 10000, difference: 1000, homeDifference: 290 });
  });

  it("每個帳戶從自己的切換日起加入這個幣別的換匯成本，早於切換日的交易被拒絕", async () => {
    const a = await jpyCash();
    const b = await jpyCash();
    await exchange(a.id, 14500, 50000, "2028-07-01");
    await send("PUT", `/accounts/${b.id}/opening-balance`, { amount: 2000, origAmount: 10000, date: "2028-07-10", source: "web" });

    // (14500 + 2000) ÷ (50000 + 10000)
    expect((await pay(b.id, 1000, "2028-07-11")).amount).toBe(275);
    const early = await postJson("/transactions", transfer({ fromAccountId: a.id, toAccountId: b.id, amount: 1000, date: "2028-07-05" }));
    expect(early.status).toBe(400);
    expect(await errorCode(early)).toBe("BEFORE_OPENING_DATE");
  });

  it("轉入帳戶之後才設的切換日晚於轉帳時，轉出那邊照樣算出去，錢不會算兩次", async () => {
    const a = await jpyCash();
    const b = await jpyCash();
    await exchange(a.id, 14500, 50000, "2028-08-01");
    await move(a.id, b.id, 10000, "2028-08-05");

    // 切換日當天 b 的錢包裡就是轉過去的 10,000 日圓，期初的台幣成本另外給。
    await send("PUT", `/accounts/${b.id}/opening-balance`, { amount: 2000, origAmount: 10000, date: "2028-08-10", source: "web" });

    // (11600 + 2000) ÷ (40000 + 10000)
    expect((await pay(b.id, 1000, "2028-08-11")).amount).toBe(272);
  });
});
