import { beforeEach, describe, expect, it } from "vitest";
import commitRequest from "../../api-examples/commit-request.json";
import transactions200 from "../../api-examples/transactions-200.json";
import { api, errorCode, postJson } from "./helpers";
import { resetLedger } from "./ledger";

beforeEach(() => resetLedger(commitRequest.ledgerVersion));

const month = (m: string) => api(`/transactions?month=${m}`);

describe("GET /api/transactions", () => {
  it("送出的交易可以依月份讀回，回應帶目前的帳本版本號", async () => {
    expect((await postJson("/commit", commitRequest)).status).toBe(200);
    const res = await month("2026-11");
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual(transactions200);
  });

  it("別的月份的交易不在列表中", async () => {
    await postJson("/commit", commitRequest);
    expect(await (await month("2026-10")).json()).toEqual({ ledgerVersion: 8, transactions: [] });
  });

  it("軟刪除的交易不在列表中", async () => {
    const deleted = structuredClone(commitRequest);
    deleted.rows.transactions[0].deleted_at = "2026-11-11T13:00:00Z" as never;
    await postJson("/commit", deleted);
    expect(await (await month("2026-11")).json()).toEqual({ ledgerVersion: 8, transactions: [] });
  });

  it("月份不是 YYYY-MM 時回 400", async () => {
    for (const m of ["", "2026-13", "2026-1", "202611", "2026-11-01"]) {
      const res = await month(m);
      expect(res.status, m).toBe(400);
      expect(await errorCode(res)).toBe("VALIDATION_ERROR");
    }
  });
});
