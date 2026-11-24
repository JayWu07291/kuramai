import { beforeEach, describe, expect, it } from "vitest";
import commitRequest from "../../api-examples/commit-request.json";
import fxCascadeRequest from "../../api-examples/commit-request-fx-cascade.json";
import fxRequest from "../../api-examples/commit-request-fx.json";
import monthlySummary200 from "../../api-examples/monthly-summary-200.json";
import { api, errorCode, postJson } from "./helpers";
import { resetLedger } from "./ledger";
import { expectSummaryIsSumOfPostings, summaryOf } from "./summary";

beforeEach(() => resetLedger(commitRequest.ledgerVersion));

const LUNCH = commitRequest.targets[0].txId;
const lunch = commitRequest.rows.transactions[0];
const EDITED_AT = "2026-11-12T08:00:00Z";

const sendLunch = (row: Partial<typeof lunch>, postings = commitRequest.rows.postings) =>
  postJson("/commit", {
    commitId: crypto.randomUUID(),
    ledgerVersion: 8,
    targets: [{ txId: LUNCH, version: 1 }],
    rows: { transactions: [{ ...lunch, updated_at: EDITED_AT, ...row }], postings },
  });

const ok = async (res: Promise<Response>) => {
  const r = await res;
  expect(r.status, await r.clone().text()).toBe(200);
};

describe("月彙總等於分錄的加總", () => {
  it("新增交易後，月彙總符合讀取範例，回應帶目前的帳本版本號", async () => {
    await ok(postJson("/commit", commitRequest));
    const res = await api("/monthly-summary?month=2026-11");
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual(monthlySummary200);
    await expectSummaryIsSumOfPostings("2026-11");
  });

  it("修改交易日到別的月份：2 個月份都重算，舊月份沒有分錄的格沒有列", async () => {
    await ok(postJson("/commit", commitRequest));
    await ok(sendLunch({ date: "2026-10-31" }));
    await expectSummaryIsSumOfPostings("2026-10", "2026-11");
    expect(await summaryOf("2026-11")).toEqual([]);
    expect(await summaryOf("2026-10")).toHaveLength(2);
  });

  it("修改金額：那一格換成新的加總，不和舊值相加", async () => {
    await ok(postJson("/commit", commitRequest));
    await ok(sendLunch({}, commitRequest.rows.postings.map((p) => ({ ...p, amount: Math.sign(p.amount) * 500_000 }))));
    await expectSummaryIsSumOfPostings("2026-11");
    expect((await summaryOf("2026-11")).map((c) => c.amount)).toEqual([500_000, -500_000]);
  });

  it("刪除交易：它的分錄不計入，沒有分錄的格沒有列", async () => {
    await ok(postJson("/commit", commitRequest));
    await ok(sendLunch({ deleted_at: EDITED_AT as never }, []));
    await expectSummaryIsSumOfPostings("2026-11");
    expect(await summaryOf("2026-11")).toEqual([]);
  });

  it("連帶交易：它的交易日所在的月份也重算，外幣帳戶的格有原幣金額", async () => {
    await resetLedger(fxRequest.ledgerVersion);
    await ok(postJson("/commit", fxRequest));
    const cascade = structuredClone(fxCascadeRequest);
    cascade.rows.transactions[0].date = "2026-10-10";
    await ok(postJson("/commit", cascade));
    await expectSummaryIsSumOfPostings("2026-10", "2026-11");
    const november = await summaryOf("2026-11");
    expect(november.find((c) => c.payment_account_id === "cash-jpy")).toEqual({
      payment_account_id: "cash-jpy",
      subcategory_id: null,
      amount: -290_000,
      orig_amount: -1_000_000,
    });
  });

  it("帳本版本號過期時月彙總不變", async () => {
    await ok(postJson("/commit", commitRequest));
    const stale = await postJson("/commit", {
      commitId: crypto.randomUUID(),
      ledgerVersion: 7,
      targets: [{ txId: LUNCH, version: 1 }],
      rows: { transactions: [{ ...lunch, date: "2026-10-31" }], postings: commitRequest.rows.postings },
    });
    expect(stale.status).toBe(409);
    expect(await (await api("/monthly-summary?month=2026-11")).json()).toEqual(monthlySummary200);
  });
});

describe("GET /api/monthly-summary", () => {
  it("別的月份的格子不在回應中", async () => {
    await ok(postJson("/commit", commitRequest));
    expect(await (await api("/monthly-summary?month=2026-10")).json()).toEqual({ ledgerVersion: 8, monthly_summary: [] });
  });

  it("月份不是 YYYY-MM 時回 400", async () => {
    for (const m of ["", "2026-13", "2026-1", "202611", "2026-11-01"]) {
      const res = await api(`/monthly-summary?month=${m}`);
      expect(res.status, m).toBe(400);
      expect(await errorCode(res)).toBe("VALIDATION_ERROR");
    }
  });
});

describe("退款抵掉同一個子類別的月支出", () => {
  it("同月的退款比支出大：子類別的格是負數，帳戶的格是正數", async () => {
    await ok(postJson("/commit", commitRequest));
    const REFUND = "5b2e8d14-7c3a-4f9e-b6d1-0a4c9e2f7b38";
    const rows = commitRequest.rows;
    await ok(
      postJson("/commit", {
        commitId: crypto.randomUUID(),
        ledgerVersion: 8,
        targets: [{ txId: REFUND, version: null }],
        rows: {
          transactions: [{ ...lunch, id: REFUND, item: "午餐退款", input: { ...lunch.input, item: "午餐退款", amount: -500_000 } }],
          postings: rows.postings.map((p) => ({ ...p, tx_id: REFUND, amount: p.amount > 0 ? -500_000 : 500_000 })),
          audit_log: rows.audit_log.map((a) => ({ ...a, tx_id: REFUND })),
        },
      }),
    );
    await expectSummaryIsSumOfPostings("2026-11");
    const november = await summaryOf("2026-11");
    expect(november.find((c) => c.subcategory_id === "lunch")?.amount).toBeLessThan(0);
    expect(november.find((c) => c.payment_account_id === "cash")?.amount).toBeGreaterThan(0);
  });
});
