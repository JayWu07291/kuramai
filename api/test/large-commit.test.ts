import { beforeEach, describe, expect, it } from "vitest";
import commitRequest from "../../api-examples/commit-request.json";
import { api, errorCode, postJson } from "./helpers";
import { resetLedger } from "./ledger";

beforeEach(() => resetLedger(commitRequest.ledgerVersion));

type Body = typeof commitRequest;

/** 範例的午餐記 count 次：每筆是新的目標交易，帶自己的 2 筆分錄和稽核紀錄。月彙總是加總後的新值。 */
function lunches(count: number, ids = Array.from({ length: count }, () => crypto.randomUUID())): Body {
  const [tx] = commitRequest.rows.transactions;
  const body = structuredClone(commitRequest);
  body.targets = ids.map((txId) => ({ txId, version: null }));
  body.rows.transactions = ids.map((id, i) => ({ ...tx, id, item: `午餐 ${i + 1}` }));
  body.rows.postings = ids.flatMap((id) => commitRequest.rows.postings.map((p) => ({ ...p, tx_id: id })));
  body.rows.audit_log = ids.flatMap((id) => commitRequest.rows.audit_log.map((a) => ({ ...a, tx_id: id })));
  body.rows.monthly_summary = commitRequest.rows.monthly_summary.map((s) => ({ ...s, amount: s.amount * count }));
  return body;
}

const month = async () =>
  (await (await api("/transactions?month=2026-11")).json()) as { ledgerVersion: number; transactions: { item: string; postings: unknown[] }[] };

describe("POST /api/commit 大批送出", () => {
  it("參數超過 100 個的送出整批寫入，每筆交易帶它的分錄", async () => {
    // 30 筆交易、60 筆分錄、稽核紀錄：每張資料表的參數都超過 100 個。
    const res = await postJson("/commit", lunches(30));
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual({ ledgerVersion: 8 });
    const after = await month();
    expect(after.transactions).toHaveLength(30);
    expect(after.transactions.every((t) => t.postings.length === 2)).toBe(true);
    const summary = await (await api("/monthly-summary?month=2026-11")).json();
    expect(summary).toEqual({
      ledgerVersion: 8,
      monthly_summary: [
        { payment_account_id: null, subcategory_id: "lunch", amount: 5400 },
        { payment_account_id: "cash", subcategory_id: null, amount: -5400 },
      ],
    });
  });

  it("最後一列違反 UNIQUE 時回 400，前面的列也沒有寫入，帳本版本號不變", async () => {
    expect((await postJson("/commit", commitRequest)).status).toBe(200);
    const existing = commitRequest.targets[0].txId;
    const ids = [...Array.from({ length: 29 }, () => crypto.randomUUID()), existing];
    const body = { ...lunches(30, ids), commitId: crypto.randomUUID(), ledgerVersion: 8 };
    const res = await postJson("/commit", body);
    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
    const after = await month();
    expect(after.ledgerVersion).toBe(8);
    expect(after.transactions.map((t) => t.item)).toEqual(["午餐"]);
  });
});
