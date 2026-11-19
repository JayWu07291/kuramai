import { beforeEach, describe, expect, it } from "vitest";
import commitRequest from "../../api-examples/commit-request.json";
import byId200 from "../../api-examples/transactions-by-id-200.json";
import { api, errorCode, postJson } from "./helpers";
import { resetLedger } from "./ledger";

beforeEach(() => resetLedger(commitRequest.ledgerVersion));

const LUNCH = commitRequest.rows.transactions[0].id;
const DINNER = "4b8e2d61-9c3f-4a7e-b5d1-8f2a6c0e3d97";

const byId = (...ids: string[]) => api(`/transactions-by-id?${ids.map((id) => `id=${encodeURIComponent(id)}`).join("&")}`);

/** 送出範例的午餐（7 → 8），再在同一個送出中刪除午餐、新增晚餐（8 → 9）。 */
async function lunchDeletedAndDinnerAdded() {
  expect((await postJson("/commit", commitRequest)).status).toBe(200);
  const lunch = commitRequest.rows.transactions[0];
  const dinner = {
    ...lunch,
    id: DINNER,
    item: "晚餐",
    created_at: "2026-11-11T19:00:00Z",
    updated_at: "2026-11-11T19:00:00Z",
    input: { ...lunch.input, item: "晚餐" },
  };
  const res = await postJson("/commit", {
    commitId: crypto.randomUUID(),
    ledgerVersion: 8,
    targets: [
      { txId: LUNCH, version: 1 },
      { txId: DINNER, version: null },
    ],
    rows: {
      transactions: [{ ...lunch, updated_at: "2026-11-12T08:00:00Z", deleted_at: "2026-11-12T08:00:00Z" }, dinner],
      postings: commitRequest.rows.postings.map((p) => ({ ...p, tx_id: DINNER })),
    },
  });
  expect(res.status).toBe(200);
}

describe("GET /api/transactions-by-id", () => {
  it("一次讀回多筆交易，依 id 的順序，包含已刪除的交易；不存在的 id 不在結果中", async () => {
    await lunchDeletedAndDinnerAdded();
    const res = await byId(DINNER, LUNCH, "no-such");
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual(byId200);
  });

  it("已刪除的交易帶 deleted_at 和刪除後的版本，讓同步套件分辨「已被別台刪除」和「不存在」", async () => {
    await lunchDeletedAndDinnerAdded();
    const body = (await (await byId(LUNCH)).json()) as { transactions: { version: number; deleted_at: string | null }[] };
    expect(body.transactions).toHaveLength(1);
    expect(body.transactions[0]).toMatchObject({ version: 2, deleted_at: "2026-11-12T08:00:00Z" });
  });

  it("同一個 id 帶 2 次時只回 1 筆", async () => {
    await lunchDeletedAndDinnerAdded();
    const body = (await (await byId(DINNER, DINNER)).json()) as { transactions: unknown[] };
    expect(body.transactions).toHaveLength(1);
  });

  it("沒有帶 id 時回 400", async () => {
    const res = await api("/transactions-by-id");
    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
  });

  it("id 是空字串時回 400，不略過它", async () => {
    const res = await byId(LUNCH, "");
    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
  });
});
