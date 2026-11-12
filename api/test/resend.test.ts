import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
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

  describe("送出編號只保留 30 天", () => {
    const DAY = 24 * 60 * 60 * 1000;
    const start = new Date("2026-11-11T12:30:00Z");

    beforeEach(() => {
      vi.useFakeTimers({ toFake: ["Date"] });
      vi.setSystemTime(start);
    });
    afterEach(() => vi.useRealTimers());

    /** 送出範例，過了 days 天後有另一次送出，再用範例的編號重送。 */
    const resendAfter = async (days: number) => {
      expect((await postJson("/commit", commitRequest)).status).toBe(200);
      vi.setSystemTime(start.getTime() + days * DAY);
      const other = { commitId: crypto.randomUUID(), ledgerVersion: 8, targets: [], rows: { tags: [{ id: "trip", name: "旅行", sort_order: 1 }] } };
      expect((await postJson("/commit", other)).status).toBe(200);
      return postJson("/commit", commitRequest);
    };

    it("29 天後重送仍回當時的回應", async () => {
      const res = await resendAfter(29);
      expect(res.status).toBe(200);
      expect(await res.json()).toEqual(commit200);
    });

    it("超過 30 天的送出編號在之後的送出時刪除，再用它重送就當成新的送出", async () => {
      // 編號已刪除：範例的帳本版本號 7 已經過期，回 409。
      expect((await resendAfter(31)).status).toBe(409);
    });

    it("超過 30 天的送出編號，中間沒有別的送出也不再回當時的回應", async () => {
      expect((await postJson("/commit", commitRequest)).status).toBe(200);
      vi.setSystemTime(start.getTime() + 31 * DAY);
      // 範例的帳本版本號 7 已經過期：當成新的送出，回 409。
      expect((await postJson("/commit", commitRequest)).status).toBe(409);
    });
  });
});
