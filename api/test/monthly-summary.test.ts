import { beforeEach, describe, expect, it } from "vitest";
import commitRequest from "../../api-examples/commit-request.json";
import monthlySummary200 from "../../api-examples/monthly-summary-200.json";
import { api, errorCode, postJson } from "./helpers";
import { resetLedger } from "./ledger";

beforeEach(() => resetLedger(commitRequest.ledgerVersion));

const summary = (m: string) => api(`/monthly-summary?month=${m}`);

type Cell = (typeof commitRequest.rows.monthly_summary)[number];

/** 帳本版本號 8 時的第二次送出：只帶月彙總，不帶交易。 */
const sendSummary = (monthly_summary: Cell[]) =>
  postJson("/commit", { commitId: crypto.randomUUID(), ledgerVersion: 8, targets: [], rows: { monthly_summary } });

describe("GET /api/monthly-summary", () => {
  it("送出的月彙總可以依月份讀回，回應帶目前的帳本版本號", async () => {
    expect((await postJson("/commit", commitRequest)).status).toBe(200);
    const res = await summary("2026-11");
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual(monthlySummary200);
  });

  it("送出時格子被覆寫成送來的值，不和舊值相加", async () => {
    expect((await postJson("/commit", commitRequest)).status).toBe(200);
    const [lunch, cash] = commitRequest.rows.monthly_summary;
    expect((await sendSummary([{ ...lunch, amount: 500 }])).status).toBe(200);
    expect(await (await summary("2026-11")).json()).toEqual({
      ledgerVersion: 9,
      monthly_summary: [
        { payment_account_id: null, subcategory_id: "lunch", amount: 500 },
        { payment_account_id: "cash", subcategory_id: null, amount: cash.amount },
      ],
    });
  });

  it("新值是 0 的格子覆寫成 0", async () => {
    expect((await postJson("/commit", commitRequest)).status).toBe(200);
    const [lunch] = commitRequest.rows.monthly_summary;
    expect((await sendSummary([{ ...lunch, amount: 0 }])).status).toBe(200);
    const body = (await (await summary("2026-11")).json()) as typeof monthlySummary200;
    expect(body.monthly_summary[0]).toEqual({ payment_account_id: null, subcategory_id: "lunch", amount: 0 });
  });

  it("別的月份的格子不在回應中", async () => {
    await postJson("/commit", commitRequest);
    expect(await (await summary("2026-10")).json()).toEqual({ ledgerVersion: 8, monthly_summary: [] });
  });

  it("帳本版本號過期時不覆寫格子", async () => {
    expect((await postJson("/commit", commitRequest)).status).toBe(200);
    const [lunch] = commitRequest.rows.monthly_summary;
    const stale = await postJson("/commit", {
      commitId: crypto.randomUUID(),
      ledgerVersion: 7,
      targets: [],
      rows: { monthly_summary: [{ ...lunch, amount: 500 }] },
    });
    expect(stale.status).toBe(409);
    expect(await (await summary("2026-11")).json()).toEqual(monthlySummary200);
  });

  it("月份不是 YYYY-MM 時回 400", async () => {
    for (const m of ["", "2026-13", "2026-1", "202611", "2026-11-01"]) {
      const res = await summary(m);
      expect(res.status, m).toBe(400);
      expect(await errorCode(res)).toBe("VALIDATION_ERROR");
    }
  });
});
