import { beforeEach, describe, expect, it } from "vitest";
import commit200 from "../../api-examples/commit-200.json";
import commitRequest from "../../api-examples/commit-request.json";
import monthlySummary200 from "../../api-examples/monthly-summary-200.json";
import transactions200 from "../../api-examples/transactions-200.json";
import { api, postJson } from "./helpers";
import { resetLedger } from "./ledger";

beforeEach(() => resetLedger(commitRequest.ledgerVersion));

const read = async (path: string) => (await api(path)).json();

describe("POST /api/commit 重送", () => {
  it("同一個送出編號送 2 次：第 2 次回 200 和當時的回應，D1 沒有新的寫入，帳本版本號只加 1 次", async () => {
    expect((await postJson("/commit", commitRequest)).status).toBe(200);
    // 重送時內容不同也不寫入：D1 只看送出編號。
    const again = structuredClone(commitRequest);
    again.rows.transactions[0].item = "重送的午餐";
    for (const p of again.rows.postings) p.amount *= 10;
    for (const s of again.rows.monthly_summary) s.amount *= 10;
    const res = await postJson("/commit", again);
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual(commit200);
    expect(await read("/transactions?month=2026-11")).toEqual(transactions200);
    expect(await read("/monthly-summary?month=2026-11")).toEqual(monthlySummary200);
  });
});
