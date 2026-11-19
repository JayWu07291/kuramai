import { beforeEach, describe, expect, it } from "vitest";
import accountTransactions200 from "../../api-examples/account-transactions-200.json";
import cashCountCascadeRequest from "../../api-examples/commit-request-cash-count-cascade.json";
import cashCountRequest from "../../api-examples/commit-request-cash-count.json";
import openingRequest from "../../api-examples/commit-request-opening.json";
import { api, errorCode, postJson } from "./helpers";
import { resetLedger } from "./ledger";
import { expectSummaryIsSumOfPostings } from "./summary";

// 期初餘額和現金盤點的送出範例（rules/cash_count_example_test.go 由 Go 規則套件產生）：
// 1. commit-request-opening.json：現金的期初餘額 1,000，開帳日 2026-11-01（帳本版本號 7 → 8）。
// 2. commit-request-cash-count.json：2026-11-11 盤點現金，錢包 900，差額 100 記成未記錄的現金支出（8 → 9）。
// 3. commit-request-cash-count-cascade.json：補記 11/05 的現金便當 100，盤點成為連帶交易，差額變成 0、沒有分錄（9 → 10）。
const COUNT = cashCountRequest.targets[0].txId;

beforeEach(() => resetLedger(openingRequest.ledgerVersion));

const read = async (path: string) => {
  const res = await api(path);
  expect(res.status, path).toBe(200);
  return res.json() as Promise<any>;
};

const send = async (body: unknown) => {
  const res = await postJson("/commit", body);
  expect(res.status, await res.clone().text()).toBe(200);
};

describe("期初餘額和現金盤點的送出", () => {
  it("期初餘額寫入後，帳戶餘額和月彙總都有它", async () => {
    await send(openingRequest);
    expect(await read("/balances")).toEqual({
      ledgerVersion: 8,
      balances: [
        { payment_account_id: "cash", amount: 1000 },
        { payment_account_id: "esun", amount: 0 },
      ],
    });
    expect(await read("/monthly-summary?month=2026-11")).toEqual({
      ledgerVersion: 8,
      monthly_summary: [{ payment_account_id: "cash", subcategory_id: null, amount: 1000, orig_amount: null }],
    });
  });

  it("現金盤點寫入後，現金的餘額等於實際金額，差額在未記錄的現金支出", async () => {
    await send(openingRequest);
    await send(cashCountRequest);
    expect(await read("/balances")).toEqual({
      ledgerVersion: 9,
      balances: [
        { payment_account_id: "cash", amount: 900 },
        { payment_account_id: "esun", amount: 0 },
      ],
    });
    expect(await read("/monthly-summary?month=2026-11")).toEqual({
      ledgerVersion: 9,
      monthly_summary: [
        { payment_account_id: null, subcategory_id: "unrecorded-cash", amount: 100, orig_amount: null },
        { payment_account_id: "cash", subcategory_id: null, amount: 900, orig_amount: null },
      ],
    });
  });

  it("交易列表讀回現金盤點的實際金額", async () => {
    await send(openingRequest);
    await send(cashCountRequest);
    const { transactions } = await read("/transactions?month=2026-11");
    expect(transactions.find((t: { id: string }) => t.id === COUNT)).toMatchObject({ kind: "cash_count", actual_amount: 900, version: 1 });
  });

  it("修改現金盤點的實際金額：actual_amount 跟著覆寫", async () => {
    await send(openingRequest);
    await send(cashCountRequest);
    const edited = structuredClone(cashCountRequest);
    edited.commitId = crypto.randomUUID();
    edited.ledgerVersion = 9;
    edited.targets = [{ txId: COUNT, version: 1 as never }];
    edited.rows.transactions[0].actual_amount = 950;
    edited.rows.postings = edited.rows.postings.map((p) => ({ ...p, amount: Math.sign(p.amount) * 50 }));
    edited.rows.audit_log = [];
    await send(edited);
    const { transactions } = await read("/transactions?month=2026-11");
    expect(transactions.find((t: { id: string }) => t.id === COUNT)).toMatchObject({ actual_amount: 950, version: 2 });
  });
});

describe("差額是 0 的現金盤點", () => {
  it("沒有分錄的現金盤點可以送出，交易列表回傳它", async () => {
    await send(openingRequest);
    const zero = structuredClone(cashCountRequest);
    zero.rows.transactions[0].actual_amount = 1000;
    zero.rows.transactions[0].input.actualAmount = 1000;
    zero.rows.postings = [];
    // 稽核紀錄照規則套件送出的：實際金額 1000、差額 0、帳上餘額 1000。
    const newValue: Record<string, string> = { actualAmount: "1000", amount: "0", bookBalance: "1000" };
    zero.rows.audit_log = zero.rows.audit_log.map((a) => ({ ...a, new_value: newValue[a.field] ?? a.new_value }));
    await send(zero);
    const { transactions } = await read("/transactions?month=2026-11");
    expect(transactions.find((t: { id: string }) => t.id === COUNT)).toMatchObject({ kind: "cash_count", actual_amount: 1000, postings: [] });
    expect((await read("/balances")).balances).toContainEqual({ payment_account_id: "cash", amount: 1000 });
    await expectSummaryIsSumOfPostings("2026-11");
  });

  // commit-request-cash-count-cascade.json：補記 11/05 的現金便當 100，盤點成為連帶交易，差額變成 0（9 → 10）。
  it("連帶重算後差額變成 0 的盤點：交易列留著，舊分錄刪除", async () => {
    await send(openingRequest);
    await send(cashCountRequest);
    await send(cashCountCascadeRequest);
    const { transactions } = await read("/transactions?month=2026-11");
    expect(transactions.find((t: { id: string }) => t.id === COUNT)).toMatchObject({ actual_amount: 900, version: 1, postings: [] });
    expect((await read("/balances")).balances).toContainEqual({ payment_account_id: "cash", amount: 900 });
    await expectSummaryIsSumOfPostings("2026-11");
  });
});

describe("GET /api/account-transactions", () => {
  it("一個付款帳戶的交易的讀取符合讀取範例：記在這個帳戶上的全部交易，每筆帶全部分錄", async () => {
    await send(openingRequest);
    await send(cashCountRequest);
    expect(await read("/account-transactions?account=cash")).toEqual(accountTransactions200);
  });

  it("別的帳戶的交易和刪除的交易不在結果中", async () => {
    await send(openingRequest);
    await send(cashCountRequest);
    const deleted = structuredClone(cashCountRequest);
    deleted.commitId = crypto.randomUUID();
    deleted.ledgerVersion = 9;
    deleted.targets = [{ txId: COUNT, version: 1 as never }];
    deleted.rows.transactions[0].deleted_at = "2026-11-12T08:00:00Z" as never;
    deleted.rows.postings = [];
    deleted.rows.audit_log = [];
    await send(deleted);
    const { transactions } = await read("/account-transactions?account=cash");
    expect(transactions.map((t: { id: string }) => t.id)).toEqual(["opening-balance-cash"]);
    expect(await read("/account-transactions?account=esun")).toEqual({ ledgerVersion: 10, transactions: [] });
  });

  it("沒有 account 時回 400", async () => {
    const res = await api("/account-transactions");
    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
  });
});
