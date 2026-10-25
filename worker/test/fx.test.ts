import { env } from "cloudflare:test";
import { afterAll, beforeAll, beforeEach, describe, expect, it } from "vitest";
import { type FxSource, setFxSource } from "../src/fx";
import { api, bootstrap, errorCode, expense, income, newAccount, postJson, summaryOf, transfer } from "./helpers";

// 假的匯率模組：記下被問了哪些幣別和日期，failing 時丟出錯誤。
const RATES: Record<string, number> = { JPY: 0.2134, USD: 32.48 };
let calls: string[] = [];
let failing = false;
/** 不回應：測逾時用。 */
let hanging = false;
const fakeSource: FxSource = async (currency, date) => {
  calls.push(`${currency} ${date}`);
  if (hanging) return new Promise<number>(() => {});
  if (failing) throw new Error("匯率服務掛了");
  const rate = RATES[currency];
  if (rate === undefined) throw new Error(`沒有 ${currency} 的匯率`);
  return rate;
};

let accounts: Awaited<ReturnType<typeof bootstrap>>;
let restore: FxSource;
beforeAll(async () => {
  restore = setFxSource(fakeSource);
  accounts = await bootstrap();
});
afterAll(() => setFxSource(restore));
beforeEach(async () => {
  calls = [];
  failing = false;
  hanging = false;
  await env.DB.exec("DELETE FROM fx_failures");
});

/** 匯率服務恢復：清掉失敗紀錄，下次讀取不必等退避的 10 分鐘就會再抓。 */
async function recover() {
  failing = false;
  await env.DB.exec("DELETE FROM fx_failures");
}

const send = (method: string, id: string, body: unknown) =>
  api(`/transactions/${id}`, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

/** 刷卡付外幣：記在一個新的台幣銀行帳戶上，交易日每個測試各自不同，匯率快取才不會互相影響。 */
async function foreign(date: string, overrides: Record<string, unknown> = {}) {
  const account = await newAccount();
  const tx = expense({
    date,
    categoryId: accounts.category("午餐").id,
    paymentAccountId: account.id,
    paymentMethod: "card",
    currency: "JPY",
    amount: 180,
    ...overrides,
  });
  const res = await postJson("/transactions", tx);
  return { res, tx, account, body: (await res.json()) as any };
}

async function postingsOf(txId: string) {
  const { results } = await env.DB.prepare(
    "SELECT amount, orig_currency, orig_amount, fx_rate, is_estimate FROM postings WHERE tx_id = ? ORDER BY amount DESC, orig_amount DESC",
  )
    .bind(txId)
    .all();
  return results;
}

describe("外幣交易的估算金額", () => {
  it("台幣金額是原幣金額乘上交易日匯率，四捨五入成整數，並標成估算", async () => {
    const { res, tx, body } = await foreign("2025-01-03", { amount: 180 });

    expect(res.status).toBe(201);
    // 180 × 0.2134 = 38.412
    expect(body).toMatchObject({ amount: 38, isEstimate: true, foreign: { currency: "JPY", amount: 180, rate: 0.2134 } });
    expect(await postingsOf(tx.id)).toEqual([
      { amount: 38, orig_currency: "JPY", orig_amount: 180, fx_rate: 0.2134, is_estimate: 1 },
      { amount: -38, orig_currency: "JPY", orig_amount: -180, fx_rate: 0.2134, is_estimate: 1 },
    ]);
    expect(calls).toEqual(["JPY 2025-01-03"]);
  });

  it("剛好在 .5 時正負兩邊一樣進位，分錄仍然平衡", async () => {
    // 50 × 32.49 = 1624.5
    RATES.USD = 32.49;
    const { body, tx } = await foreign("2025-01-04", { currency: "USD", amount: 50 });
    RATES.USD = 32.48;

    expect(body.amount).toBe(1625);
    const sum = (await postingsOf(tx.id)).reduce((s: number, p: any) => s + p.amount, 0);
    expect(sum).toBe(0);
  });

  it("台幣交易不是估算，也沒有原幣資料", async () => {
    const res = await postJson("/transactions", expense({ categoryId: accounts.category("午餐").id, date: "2025-01-05" }));

    expect(await res.json()).toMatchObject({ isEstimate: false, foreign: null });
    expect(calls).toEqual([]);
  });

  it("估算金額計入月支出", async () => {
    const before = (await summaryOf("2025-02")).expense;

    await foreign("2025-02-01", { amount: 1000 });

    expect((await summaryOf("2025-02")).expense).toBe(before + 213);
  });

  it("列表和單筆讀取都標出估算金額", async () => {
    const { tx } = await foreign("2025-03-01");

    const list: any = await (await api("/transactions?month=2025-03")).json();
    const one: any = await (await api(`/transactions/${tx.id}`)).json();

    expect(list.transactions.find((t: any) => t.id === tx.id)).toMatchObject({ amount: 38, isEstimate: true });
    expect(one).toMatchObject({ amount: 38, isEstimate: true, foreign: { currency: "JPY", amount: 180 } });
  });
});

describe("匯率快取", () => {
  it("同一天同一個幣別只向外部抓一次", async () => {
    await foreign("2025-04-01");
    await foreign("2025-04-01", { amount: 500 });
    await api("/fx?currency=JPY&date=2025-04-01");

    expect(calls).toEqual(["JPY 2025-04-01"]);
  });

  it("不同天或不同幣別各抓一次", async () => {
    await foreign("2025-04-02");
    await foreign("2025-04-03");
    await foreign("2025-04-03", { currency: "USD", amount: 10 });

    expect(calls).toEqual(["JPY 2025-04-02", "JPY 2025-04-03", "USD 2025-04-03"]);
  });

  it("抓失敗不會存下匯率，退避過後再抓", async () => {
    failing = true;
    await api("/fx?currency=JPY&date=2025-04-04");
    await recover();
    await api("/fx?currency=JPY&date=2025-04-04");

    expect(calls).toEqual(["JPY 2025-04-04", "JPY 2025-04-04"]);
  });
});

describe("匯率服務掛掉時", () => {
  const minutesAgo = (n: number) => new Date(Date.now() - n * 60_000).toISOString();

  it("抓失敗後 10 分鐘內，同一個幣別和交易日不再向外部抓", async () => {
    failing = true;
    await api("/fx?currency=JPY&date=2025-04-05");
    failing = false;

    const res = await api("/fx?currency=JPY&date=2025-04-05");

    expect(res.status).toBe(503);
    expect(calls).toEqual(["JPY 2025-04-05"]);
  });

  it("別的幣別或交易日不受影響", async () => {
    failing = true;
    await api("/fx?currency=JPY&date=2025-04-06");
    failing = false;

    expect((await api("/fx?currency=USD&date=2025-04-06")).status).toBe(200);
    expect((await api("/fx?currency=JPY&date=2025-04-07")).status).toBe(200);
  });

  it("過了 10 分鐘會再抓，抓到後清掉失敗紀錄", async () => {
    failing = true;
    await api("/fx?currency=JPY&date=2025-04-08");
    failing = false;
    await env.DB.prepare("UPDATE fx_failures SET failed_at = ?").bind(minutesAgo(11)).run();

    const res = await api("/fx?currency=JPY&date=2025-04-08");

    expect(res.status).toBe(200);
    expect(calls).toEqual(["JPY 2025-04-08", "JPY 2025-04-08"]);
    expect((await env.DB.prepare("SELECT COUNT(*) AS n FROM fx_failures").first<number>("n"))).toBe(0);
  });

  it("讀列表時不會為每個待補算的交易重抓", async () => {
    failing = true;
    await foreign("2025-04-09");
    await foreign("2025-04-09", { amount: 500 });
    calls = [];

    await api("/transactions?month=2025-04");
    await summaryOf("2025-04");

    expect(calls).toEqual([]);
  });

  it("外部請求超過 3 秒就當作失敗", async () => {
    hanging = true;
    const started = Date.now();

    const res = await api("/fx?currency=JPY&date=2025-04-10");

    expect(res.status).toBe(503);
    expect(Date.now() - started).toBeLessThan(4500);
    expect((await env.DB.prepare("SELECT COUNT(*) AS n FROM fx_failures").first<number>("n"))).toBe(1);
  }, 10_000);
});

describe("GET /api/fx", () => {
  it("回傳這個幣別在這一天對台幣的匯率", async () => {
    const res = await api("/fx?currency=USD&date=2025-05-01");

    expect(res.status).toBe(200);
    expect(await res.json()).toEqual({ currency: "USD", date: "2025-05-01", rate: 32.48 });
  });

  it("匯率模組失敗時回傳 503", async () => {
    failing = true;

    const res = await api("/fx?currency=USD&date=2025-05-02");

    expect(res.status).toBe(503);
    expect(await errorCode(res)).toBe("FX_UNAVAILABLE");
  });

  it.each([
    ["不支援的幣別", "currency=XYZ&date=2025-05-03"],
    ["台幣", "currency=TWD&date=2025-05-03"],
    ["日期格式錯誤", "currency=JPY&date=2025/05/03"],
    ["沒帶幣別", "date=2025-05-03"],
  ])("%s被拒絕", async (_label, query) => {
    const res = await api(`/fx?${query}`);

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
  });
});

describe("匯率模組失敗時", () => {
  it("交易照樣存入，估算金額先留空，也不計入月支出", async () => {
    const before = (await summaryOf("2025-06")).expense;
    failing = true;

    const { res, body, tx } = await foreign("2025-06-01");

    expect(res.status).toBe(201);
    expect(body).toMatchObject({ amount: null, isEstimate: true, foreign: { currency: "JPY", amount: 180, rate: null } });
    expect(await postingsOf(tx.id)).toEqual([
      { amount: 0, orig_currency: "JPY", orig_amount: 180, fx_rate: null, is_estimate: 1 },
      { amount: 0, orig_currency: "JPY", orig_amount: -180, fx_rate: null, is_estimate: 1 },
    ]);
    // 讀彙總時也會試著補算，這時候還是失敗。
    expect((await summaryOf("2025-06")).expense).toBe(before);
  });

  it("之後讀取時補算估算金額，彙總也跟著更新", async () => {
    const before = (await summaryOf("2025-07")).expense;
    failing = true;
    const { tx } = await foreign("2025-07-01");
    await recover();

    const list: any = await (await api("/transactions?month=2025-07")).json();

    expect(list.transactions.find((t: any) => t.id === tx.id)).toMatchObject({
      amount: 38,
      foreign: { currency: "JPY", amount: 180, rate: 0.2134 },
    });
    expect((await summaryOf("2025-07")).expense).toBe(before + 38);
  });

  it("讀彙總時也會補算", async () => {
    const before = (await summaryOf("2025-08")).expense;
    failing = true;
    await foreign("2025-08-01");
    await recover();

    expect((await summaryOf("2025-08")).expense).toBe(before + 38);
  });

  it("補算過一次後，再讀不會重複計入彙總", async () => {
    const before = (await summaryOf("2025-09")).expense;
    failing = true;
    await foreign("2025-09-01");
    await recover();

    await summaryOf("2025-09");
    await api("/transactions?month=2025-09");

    expect((await summaryOf("2025-09")).expense).toBe(before + 38);
  });

  it("修改時補算估算金額", async () => {
    failing = true;
    const { tx } = await foreign("2025-10-01");
    await recover();

    const res = await send("PATCH", tx.id, { version: 1, item: "拉麵" });

    expect(await res.json()).toMatchObject({ item: "拉麵", amount: 38, foreign: { rate: 0.2134 } });
  });

  it("刪除的交易不補算，也不會回到彙總裡", async () => {
    const before = (await summaryOf("2025-11")).expense;
    failing = true;
    const { tx } = await foreign("2025-11-01");
    await send("DELETE", tx.id, { version: 1 });
    await recover();

    await api("/transactions?month=2025-11");

    expect((await summaryOf("2025-11")).expense).toBe(before);
    expect((await postingsOf(tx.id)).map((p: any) => p.amount)).toEqual([0, 0]);
  });
});

describe("修改外幣交易", () => {
  it("改原幣金額時重算估算金額，彙總跟著調整", async () => {
    const before = (await summaryOf("2025-12")).expense;
    const { tx } = await foreign("2025-12-01", { amount: 180 });

    const res = await send("PATCH", tx.id, { version: 1, amount: 1000 });

    expect(await res.json()).toMatchObject({ amount: 213, foreign: { currency: "JPY", amount: 1000 } });
    expect((await summaryOf("2025-12")).expense).toBe(before + 213);
  });

  it("沒帶金額時沿用原幣金額", async () => {
    const { tx } = await foreign("2024-01-02", { amount: 180 });

    const res = await send("PATCH", tx.id, { version: 1, note: "一蘭" });

    expect(await res.json()).toMatchObject({ amount: 38, foreign: { amount: 180 } });
  });

  it("改回台幣時金額就是輸入的金額，不再是估算", async () => {
    const { tx } = await foreign("2024-01-03");

    const res = await send("PATCH", tx.id, { version: 1, currency: "TWD", amount: 40 });

    expect(await res.json()).toMatchObject({ amount: 40, isEstimate: false, foreign: null });
    expect(await postingsOf(tx.id)).toEqual([
      { amount: 40, orig_currency: null, orig_amount: null, fx_rate: null, is_estimate: 0 },
      { amount: -40, orig_currency: null, orig_amount: null, fx_rate: null, is_estimate: 0 },
    ]);
  });

  it("換幣別時沒帶金額被拒絕，不會把日圓 180 當成台幣 180", async () => {
    const { tx } = await foreign("2024-01-06");

    const res = await send("PATCH", tx.id, { version: 1, currency: "TWD" });

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
  });

  it("台幣交易改成外幣時算出估算金額", async () => {
    const account = await newAccount();
    const tx = expense({
      date: "2024-01-04",
      categoryId: accounts.category("午餐").id,
      paymentAccountId: account.id,
      paymentMethod: "card",
    });
    await postJson("/transactions", tx);

    const res = await send("PATCH", tx.id, { version: 1, currency: "JPY", amount: 180 });

    expect(await res.json()).toMatchObject({ amount: 38, isEstimate: true, foreign: { currency: "JPY" } });
  });

  it("稽核紀錄記原幣金額和幣別", async () => {
    const { tx } = await foreign("2024-01-05", { amount: 180 });
    await send("PATCH", tx.id, { version: 1, amount: 200 });

    const { results } = await env.DB.prepare(
      "SELECT field, old_value, new_value, reason FROM audit_log WHERE tx_id = ? AND field IN ('amount', 'currency') ORDER BY id",
    )
      .bind(tx.id)
      .all();

    expect(results).toEqual([
      { field: "amount", old_value: null, new_value: "180", reason: "新增" },
      { field: "currency", old_value: null, new_value: '"JPY"', reason: "新增" },
      { field: "amount", old_value: "180", new_value: "200", reason: "修改" },
    ]);
  });
});

describe("外幣只能從台幣銀行帳戶刷卡或轉帳支付", () => {
  it("用現金帳戶付外幣被拒絕（外幣現金沒有估算金額）", async () => {
    const res = await postJson(
      "/transactions",
      expense({
        date: "2024-02-01",
        categoryId: accounts.category("午餐").id,
        paymentAccountId: accounts.paymentAccount("現金").id,
        paymentMethod: "cash",
        currency: "JPY",
      }),
    );

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("FOREIGN_CURRENCY_NOT_ALLOWED");
    expect(calls).toEqual([]);
  });

  it("收入不能用外幣", async () => {
    const res = await postJson(
      "/transactions",
      income({ date: "2024-02-02", categoryId: accounts.incomeCategory("薪資").id, currency: "USD" }),
    );

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("FOREIGN_CURRENCY_NOT_ALLOWED");
  });

  it("轉帳不能帶幣別", async () => {
    const res = await postJson(
      "/transactions",
      transfer({
        fromAccountId: accounts.paymentAccount("郵局").id,
        toAccountId: accounts.paymentAccount("現金").id,
        currency: "JPY",
      }),
    );

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
  });

  it("不支援的幣別被拒絕", async () => {
    const { res, body } = await foreign("2024-02-03", { currency: "XYZ" });

    expect(res.status).toBe(400);
    expect(body.error.code).toBe("VALIDATION_ERROR");
  });
});

describe("外幣金額可以有小數", () => {
  it("美元 9.99 依匯率估算成整數台幣，原幣金額照存", async () => {
    // 9.99 × 32.48 = 324.4752
    const { res, body, tx } = await foreign("2024-03-01", { currency: "USD", amount: 9.99 });

    expect(res.status).toBe(201);
    expect(body).toMatchObject({ amount: 324, foreign: { currency: "USD", amount: 9.99, rate: 32.48 } });
    expect((await postingsOf(tx.id)).map((p: any) => p.orig_amount)).toEqual([9.99, -9.99]);
  });

  it("超過兩位小數被拒絕", async () => {
    const { res } = await foreign("2024-03-02", { currency: "USD", amount: 9.999 });

    expect(res.status).toBe(400);
  });

  it("台幣金額仍然必須是整數", async () => {
    const res = await postJson("/transactions", expense({ categoryId: accounts.category("午餐").id, amount: 12.5 }));

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
  });

  it("改成台幣時金額有小數被拒絕", async () => {
    const { tx } = await foreign("2024-03-03", { currency: "USD", amount: 9.99 });

    const res = await send("PATCH", tx.id, { version: 1, currency: "TWD", amount: 9.99 });

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
  });

  it("轉帳金額必須是整數", async () => {
    const res = await postJson(
      "/transactions",
      transfer({ fromAccountId: accounts.paymentAccount("郵局").id, toAccountId: accounts.paymentAccount("現金").id, amount: 10.5 }),
    );

    expect(res.status).toBe(400);
  });
});
