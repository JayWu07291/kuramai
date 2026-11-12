import { beforeEach, describe, expect, it } from "vitest";
import commitRequest from "../../api-examples/commit-request.json";
import merchantRequest from "../../api-examples/commit-request-merchant.json";
import settingsRequest from "../../api-examples/commit-request-settings.json";
import merchants200 from "../../api-examples/merchants-200.json";
import { api, errorCode, postJson } from "./helpers";
import { resetLedger } from "./ledger";

beforeEach(() => resetLedger(commitRequest.ledgerVersion));

const read = async (path: string) => {
  const res = await api(path);
  expect(res.status, path).toBe(200);
  return res.json() as Promise<any>;
};

/** 依序送出送出範例、設定範例（新增店家鼎泰豐）和店家範例（在鼎泰豐吃午餐），帳本版本號 7 → 10。 */
async function sendExamples() {
  for (const body of [commitRequest, settingsRequest, merchantRequest]) {
    const res = await postJson("/commit", body);
    expect(res.status, await res.clone().text()).toBe(200);
  }
}

describe("店家", () => {
  it("帶店家的交易可以寫入，也能讀回", async () => {
    await sendExamples();
    const { transactions } = await read("/transactions?month=2026-11");
    const [sent] = merchantRequest.rows.transactions;
    const got = transactions.find((t: { id: string }) => t.id === sent.id);
    expect(got).toMatchObject({ merchant_id: "dintaifung", item: "午餐" });
    expect(transactions.find((t: { id: string }) => t.id === commitRequest.rows.transactions[0].id).merchant_id).toBeNull();
  });

  it("店家清單的回應符合讀取範例", async () => {
    await sendExamples();
    expect(await read("/merchants")).toEqual(merchants200);
  });

  it("2 次送出寫同一個店家時，後送出的值留下", async () => {
    await sendExamples();
    const [merchant] = settingsRequest.rows.merchants;
    const body = { commitId: crypto.randomUUID(), ledgerVersion: 10, targets: [], rows: { merchants: [{ ...merchant, name: "鼎泰豐信義店" }] } };
    expect((await postJson("/commit", body)).status).toBe(200);
    expect((await read("/merchants")).merchants).toEqual([{ ...merchant, name: "鼎泰豐信義店" }]);
  });

  /** 從店家範例改出一個格式錯誤的請求（帳本版本號 9，先送出前 2 個範例）。 */
  const broken = (edit: (rows: any) => void) => {
    const body = structuredClone(merchantRequest) as any;
    edit(body.rows);
    return body;
  };

  const malformed: [string, unknown][] = [
    ["交易缺少 merchant_id", broken((r) => delete r.transactions[0].merchant_id)],
    ["交易的店家不存在（外鍵）", broken((r) => (r.transactions[0].merchant_id = "no-such-merchant"))],
    ["店家缺少 last_item", broken((r) => delete r.merchants[0].last_item)],
    ["店家有不認得的欄位", broken((r) => (r.merchants[0].sort_order = 1))],
    ["店家的上次子類別不存在（外鍵）", broken((r) => (r.merchants[0].last_subcategory_id = "no-such-subcategory"))],
    ["同一個店家送 2 次", broken((r) => r.merchants.push({ ...r.merchants[0], name: "鼎泰豐 2" }))],
  ];

  it.each(malformed)("格式錯誤時回 400，D1 沒有寫入：%s", async (_, body) => {
    expect((await postJson("/commit", commitRequest)).status).toBe(200);
    expect((await postJson("/commit", settingsRequest)).status).toBe(200);
    const res = await postJson("/commit", body);
    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
    expect(await read("/merchants")).toMatchObject({ ledgerVersion: 9, merchants: [{ last_item: null }] });
  });
});
