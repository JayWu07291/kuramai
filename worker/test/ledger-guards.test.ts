import { env } from "cloudflare:test";
import { beforeAll, describe, expect, it } from "vitest";
import { countCash, recountCash } from "../src/cash-count";
import { setOpeningBalance } from "../src/payment-accounts";
import { api, balanceOf, bootstrap, expense, newAccount, postJson } from "./helpers";

let lunchId: number;
beforeAll(async () => {
  lunchId = (await bootstrap()).category("午餐").id;
});

/**
 * 包一層 D1：前 times 次 batch 執行之前先跑 before，模擬 plan 讀完到 batch 寫入之間別的請求搶先寫入。
 * 回傳的 batches 是實際送出的 batch 次數。
 */
function racingDb(db: D1Database, before: () => Promise<unknown>, times: number) {
  const meter = { batches: 0 };
  const raced = new Proxy(db, {
    get(target, prop) {
      if (prop === "batch")
        return async (statements: D1PreparedStatement[]) => {
          meter.batches++;
          if (meter.batches <= times) await before();
          return target.batch(statements);
        };
      const value = Reflect.get(target, prop);
      return typeof value === "function" ? value.bind(target) : value;
    },
  });
  return { db: raced, meter };
}

async function cashAccountWith(balance: number): Promise<any> {
  const account = await newAccount({ isCash: true });
  const res = await api(`/accounts/${account.id}/opening-balance`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ amount: balance, date: "2026-10-01", source: "web" }),
  });
  expect(res.status).toBe(200);
  return account;
}

/** 在這個現金帳戶記一筆 amount 元的現金支出。 */
const spend = (accountId: number, amount: number, date = "2026-10-10") => async () => {
  const res = await postJson(
    "/transactions",
    expense({ categoryId: lunchId, paymentMethod: "cash", paymentAccountId: accountId, amount, date }),
  );
  expect(res.status).toBe(201);
};

const input = { date: "2026-10-20", dryRun: false, source: "web" as const };

/** 記一筆實際金額 actualAmount 的盤點，回傳它的 id 和目前版本。 */
async function counted(accountId: number, actualAmount: number): Promise<{ id: string; version: number }> {
  const { transactionId } = await countCash(env.DB, accountId, { ...input, actualAmount });
  const tx: any = await (await api(`/transactions/${transactionId}`)).json();
  return { id: transactionId!, version: tx.version };
}

describe("台幣現金盤點的帳上餘額 guard", () => {
  it("讀完帳上餘額後同帳戶剛好記了一筆支出：guard 擋下、重讀後差額正確，盤點後餘額等於實際金額", async () => {
    const account = await cashAccountWith(1000);
    const { db, meter } = racingDb(env.DB, spend(account.id, 100), 1);

    const result = await countCash(db, account.id, { ...input, actualAmount: 800 });

    expect(meter.batches).toBe(2);
    expect(result).toMatchObject({ bookBalance: 900, difference: 100 });
    expect((await balanceOf(account.id)).balance).toBe(800);
  });

  it("盤點日之後的交易不影響帳上餘額，不必重試", async () => {
    const account = await cashAccountWith(1000);
    const { db, meter } = racingDb(env.DB, spend(account.id, 100, "2026-10-25"), 1);

    const result = await countCash(db, account.id, { ...input, actualAmount: 800 });

    expect(meter.batches).toBe(1);
    expect(result).toMatchObject({ bookBalance: 1000, difference: 200 });
  });

  it("修改盤點時 guard 也排除這筆盤點自己：被搶先時重讀，修改後餘額等於實際金額", async () => {
    const account = await cashAccountWith(1000);
    const { id, version } = await counted(account.id, 900);
    const { db, meter } = racingDb(env.DB, spend(account.id, 50), 1);

    const result = await recountCash(db, id, { ...input, actualAmount: 700, version });

    expect(meter.batches).toBe(2);
    expect(result).toMatchObject({ bookBalance: 950, difference: 250 });
    expect((await balanceOf(account.id)).balance).toBe(700);
  });

  it("修改盤點時讀到的差額是 0 要刪掉、但被搶先：guard 擋下刪除，重讀後改成記差額", async () => {
    const account = await cashAccountWith(1000);
    const { id, version } = await counted(account.id, 900);
    const { db, meter } = racingDb(env.DB, spend(account.id, 100), 1);

    const result = await recountCash(db, id, { ...input, actualAmount: 1000, version });

    expect(meter.batches).toBe(2);
    expect(result).toMatchObject({ bookBalance: 900, difference: -100, transactionId: id });
    expect((await balanceOf(account.id)).balance).toBe(1000);
  });

  it("每次都被搶先、重試用完：回 503 BOOK_BALANCE_BUSY，訊息不提外幣帳戶", async () => {
    const account = await cashAccountWith(1000);
    const { db } = racingDb(env.DB, spend(account.id, 10), Infinity);

    const rejected = expect(countCash(db, account.id, { ...input, actualAmount: 800 })).rejects;

    await rejected.toMatchObject({ status: 503, code: "BOOK_BALANCE_BUSY", message: expect.stringContaining("帳上餘額") });
    await rejected.not.toThrow(/外幣/);
  });

  it("修改盤點每次都被搶先：同樣回 503 BOOK_BALANCE_BUSY", async () => {
    const account = await cashAccountWith(1000);
    const { id, version } = await counted(account.id, 900);
    const { db } = racingDb(env.DB, spend(account.id, 10), Infinity);

    await expect(recountCash(db, id, { ...input, actualAmount: 700, version })).rejects.toMatchObject({
      status: 503,
      code: "BOOK_BALANCE_BUSY",
    });
  });
});

describe("期初餘額的版本 guard 重試用完", () => {
  it("台幣帳戶連續撞版本：回 503 TRANSACTION_BUSY，訊息不提外幣帳戶", async () => {
    const account = await cashAccountWith(1000);
    const bump = () =>
      env.DB.prepare("UPDATE transactions SET version = version + 1 WHERE id = ?").bind(`opening-balance-${account.id}`).run();
    const { db } = racingDb(env.DB, bump, Infinity);

    const rejected = expect(
      setOpeningBalance(db, account.id, { amount: 2000, origAmount: null, date: "2026-10-01", source: "web" }),
    ).rejects;

    await rejected.toMatchObject({ status: 503, code: "TRANSACTION_BUSY" });
    await rejected.not.toThrow(/外幣/);
  });
});
