import { env } from "cloudflare:test";
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import type { Currency } from "../src/currency";
import { type FxSource, setFxSource } from "../src/fx";
import { planRevaluation } from "../src/fx-cost";
import { api, bootstrap, expense, income, newAccount, summaryOf, transfer } from "./helpers";

// 動到分錄的寫入有很多條路（交易的新增、修改、刪除，現金盤點，期初餘額，補算估算金額），
// 每一條都要自己維持兩個不變式（#85）：
// - monthly_summary 依月份和帳戶，等於沒刪除交易的分錄加總。
// - 換匯成本重算過後是穩定的：每個幣別再重算一次，不會產生任何語句。
// 這裡在一個月裡混著走過每一條路，再檢查兩個不變式。

const MONTH = "2029-03";
const day = (d: number) => `${MONTH}-${String(d).padStart(2, "0")}`;

// failing 時抓不到匯率，交易先記成待補算。
let failing = false;
const fakeSource: FxSource = async (currency) => {
  if (failing) throw new Error("匯率服務掛了");
  if (currency === "JPY") return 0.2134;
  if (currency === "USD") return 32.48;
  throw new Error(`沒有 ${currency} 的匯率`);
};

let restore: FxSource;
beforeAll(() => {
  restore = setFxSource(fakeSource);
});
afterAll(() => setFxSource(restore));

const send = async (method: string, path: string, body: unknown, status = 200): Promise<any> => {
  const res = await api(path, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  expect(res.status, `${method} ${path}`).toBe(status);
  return res.json();
};

const record = (body: Record<string, unknown>) => send("POST", "/transactions", body, 201);
const patch = (tx: any, body: Record<string, unknown>) =>
  send("PATCH", `/transactions/${tx.id}`, { version: tx.version, source: "web", ...body });
const remove = (tx: any) => send("DELETE", `/transactions/${tx.id}`, { version: tx.version, source: "web" });
const opening = (accountId: number, body: Record<string, unknown>) =>
  send("PUT", `/accounts/${accountId}/opening-balance`, { source: "web", ...body });
const count = (accountId: number, actualAmount: number, date: string) =>
  send("POST", `/accounts/${accountId}/cash-count`, { actualAmount, date, source: "web" }, 201);
const recount = (txId: string, actualAmount: number, date: string) =>
  send("PUT", `/transactions/${txId}/cash-count`, { actualAmount, date, version: 1, source: "web" });

/**
 * monthly_summary 和分錄加總對不上的 (月份, 帳戶)。期初餘額也算在內。
 * 彙總裡金額是 0 的列和沒有那一列一樣。
 */
async function summaryMismatches() {
  const { results } = await env.DB.prepare(
    `SELECT month, account_id, SUM(amount) AS diff FROM (
       SELECT month, account_id, amount FROM monthly_summary
       UNION ALL
       SELECT substr(t.date, 1, 7), p.account_id, -p.amount
       FROM postings p JOIN transactions t ON t.id = p.tx_id
       WHERE t.deleted_at IS NULL
     )
     GROUP BY month, account_id
     HAVING SUM(amount) != 0`,
  ).all();
  return results;
}

/** 每個有外幣帳戶的幣別，重算一次換匯成本會產生的語句數。 */
async function pendingRevaluations(): Promise<Record<string, number>> {
  const { results } = await env.DB.prepare(
    "SELECT DISTINCT currency FROM accounts WHERE type = 'asset' AND currency != 'TWD'",
  ).all<{ currency: Currency }>();
  const counts: Record<string, number> = {};
  for (const { currency } of results) {
    const plan = await planRevaluation(env.DB, currency, null, "system", new Date().toISOString());
    counts[currency] = plan.statements.length;
  }
  return counts;
}

describe("分錄寫入的不變式（#85）", () => {
  it("混著新增、修改、刪除、現金盤點、期初餘額和補算之後，彙總等於分錄加總，換匯成本重算是穩定的", async () => {
    const accounts = await bootstrap();
    const lunch = accounts.category("午餐").id;
    const salary = accounts.incomeCategory("薪資").id;
    const bank = await newAccount();
    const cash = await newAccount({ isCash: true });
    const jpy = await newAccount({ isCash: true, currency: "JPY" });
    const jpyBank = await newAccount({ currency: "JPY" });
    const usd = await newAccount({ isCash: true, currency: "USD" });

    // 期初餘額：台幣現金和日圓現金，日圓的再設一次（改成修改）。
    await opening(cash.id, { amount: 5000, date: day(1) });
    await opening(jpy.id, { amount: 2900, origAmount: 10000, date: day(1) });
    await opening(jpy.id, { amount: 3000, origAmount: 10000, date: day(1) });

    // 台幣的支出、收入和轉帳：改金額、改交易日跨月、刪除。
    const lunchTx = await record(expense({ categoryId: lunch, paymentAccountId: bank.id, paymentMethod: "card", amount: 180, date: day(2) }));
    await patch(lunchTx, { amount: 200, date: "2029-04-02" });
    const dropped = await record(expense({ categoryId: lunch, paymentAccountId: bank.id, paymentMethod: "card", amount: 90, date: day(2) }));
    await remove(dropped);
    await record(income({ categoryId: salary, paymentAccountId: bank.id, amount: 30000, date: day(2) }));
    const toCash = await record(transfer({ fromAccountId: bank.id, toAccountId: cash.id, amount: 2000, date: day(3) }));
    await patch(toCash, { amount: 2500 });

    // 換日圓、用日圓付款（改金額、刪除）、同幣別轉帳、換回台幣（有匯兌損益），最後改最早那筆兌換讓之後的全部重算。
    const buy = await record(transfer({ fromAccountId: bank.id, toAccountId: jpy.id, amount: 14500, toAmount: 50000, date: day(4) }));
    const paid = await record(
      expense({ categoryId: lunch, paymentAccountId: jpy.id, paymentMethod: "cash", currency: "JPY", amount: 4000, date: day(5) }),
    );
    await patch(paid, { amount: 5000 });
    const refunded = await record(
      expense({ categoryId: lunch, paymentAccountId: jpy.id, paymentMethod: "cash", currency: "JPY", amount: 1000, date: day(5) }),
    );
    await remove(refunded);
    await record(transfer({ fromAccountId: jpy.id, toAccountId: jpyBank.id, amount: 10000, date: day(6) }));
    const sell = await record(transfer({ fromAccountId: jpy.id, toAccountId: bank.id, amount: 10000, toAmount: 2800, date: day(7) }));
    expect(sell.fxGainLoss).not.toBeNull();
    await patch(buy, { amount: 15000 });

    // 現金盤點：台幣和日圓各新增一筆再修改。
    const twdCount = await count(cash.id, 7300, day(9));
    await recount(twdCount.transactionId, 7400, day(9));
    const jpyCount = await count(jpy.id, 34000, day(9));
    await recount(jpyCount.transactionId, 33500, day(9));

    // 抓不到匯率時記的：台幣銀行帳戶刷美元（估算）和美元現金付款（沒有換匯成本，改用市場匯率），之後讀取時補算。
    failing = true;
    const estimated = await record(
      expense({ categoryId: lunch, paymentAccountId: bank.id, paymentMethod: "card", currency: "USD", amount: 10, date: day(8) }),
    );
    const usdPaid = await record(
      expense({ categoryId: lunch, paymentAccountId: usd.id, paymentMethod: "cash", currency: "USD", amount: 5, date: day(8) }),
    );
    expect(estimated.amount).toBeNull();
    expect(usdPaid.amount).toBeNull();
    failing = false;
    await env.DB.exec("DELETE FROM fx_failures");
    await summaryOf(MONTH);
    expect(await (await api(`/transactions/${estimated.id}`)).json()).toMatchObject({ amount: 325 });
    expect(await (await api(`/transactions/${usdPaid.id}`)).json()).toMatchObject({ amount: 162 });

    expect(await summaryMismatches()).toEqual([]);
    expect(await pendingRevaluations()).toEqual({ JPY: 0, USD: 0 });
  });
});

describe("migration 0014", () => {
  it("把已經記下的期初餘額補進彙總", async () => {
    const account = await newAccount();
    await opening(account.id, { amount: 4321, date: "2029-05-01" });
    // 回到 migration 之前的樣子：期初餘額不在彙總裡。
    await env.DB.prepare(
      `INSERT INTO monthly_summary (month, account_id, amount)
       SELECT substr(t.date, 1, 7), p.account_id, -p.amount
       FROM transactions t JOIN postings p ON p.tx_id = t.id
       WHERE t.kind = 'opening_balance' AND t.deleted_at IS NULL
       ON CONFLICT (month, account_id) DO UPDATE SET amount = amount + excluded.amount`,
    ).run();
    expect(await summaryMismatches()).not.toEqual([]);

    const migration = env.TEST_MIGRATIONS.find((m) => m.name.startsWith("0014_"));
    if (!migration) throw new Error("找不到 migration 0014");
    for (const query of migration.queries) await env.DB.prepare(query).run();

    expect(await summaryMismatches()).toEqual([]);
  });
});
