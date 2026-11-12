import { beforeEach, describe, expect, it } from "vitest";
import commitRequest from "../../api-examples/commit-request.json";
import settingsRequest from "../../api-examples/commit-request-settings.json";
import export200 from "../../api-examples/export-200.json";
import { api, postJson } from "./helpers";
import { resetLedger } from "./ledger";

const LUNCH = commitRequest.targets[0].txId;
const DELETED_AT = "2026-11-12T10:00:00Z";

/** 刪除送出範例的午餐（帳本版本號 9 → 10）：交易列帶 deleted_at，稽核紀錄記 deletedAt。分錄和月彙總不變。 */
const deleteLunch = () =>
  postJson("/commit", {
    commitId: crypto.randomUUID(),
    ledgerVersion: 9,
    targets: [{ txId: LUNCH, version: 1 }],
    rows: {
      transactions: [{ ...commitRequest.rows.transactions[0], updated_at: DELETED_AT, deleted_at: DELETED_AT }],
      audit_log: [
        { tx_id: LUNCH, field: "deletedAt", old_value: null, new_value: JSON.stringify(DELETED_AT), reason: "刪除", actor: "iphone", created_at: DELETED_AT },
      ],
    },
  });

/** 記下午餐（7 → 8），送出帳戶、分類、標籤、品項偏好、店家（8 → 9），再刪除午餐（9 → 10）。 */
async function fillEveryTable() {
  expect((await postJson("/commit", commitRequest)).status).toBe(200);
  expect((await postJson("/commit", settingsRequest)).status).toBe(200);
  expect((await deleteLunch()).status).toBe(200);
}

type Exported = { ledgerVersion: number; transactions: { id: string; deleted_at: string | null }[] };
const exported = async () => (await (await api("/export")).json()) as Exported;

beforeEach(() => resetLedger(commitRequest.ledgerVersion));

describe("GET /api/export", () => {
  it("export 包含每一種資料表的資料，格式和範例相同", async () => {
    await fillEveryTable();
    const res = await api("/export");
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual(export200);
  });

  it("軟刪除的交易也在 export 中，deleted_at 有值", async () => {
    await fillEveryTable();
    expect((await exported()).transactions).toEqual([expect.objectContaining({ id: LUNCH, deleted_at: DELETED_AT })]);
  });

  it("export 帶目前的帳本版本號", async () => {
    await resetLedger(42);
    expect((await exported()).ledgerVersion).toBe(42);
  });
});
