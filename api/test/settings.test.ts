import { beforeEach, describe, expect, it } from "vitest";
import balances200 from "../../api-examples/balances-200.json";
import categories200 from "../../api-examples/categories-200.json";
import commitRequest from "../../api-examples/commit-request.json";
import settingsRequest from "../../api-examples/commit-request-settings.json";
import paymentAccounts200 from "../../api-examples/payment-accounts-200.json";
import tags200 from "../../api-examples/tags-200.json";
import { api, errorCode, postJson } from "./helpers";
import { resetLedger } from "./ledger";

beforeEach(() => resetLedger(commitRequest.ledgerVersion));

const read = async (path: string) => {
  const res = await api(path);
  expect(res.status, path).toBe(200);
  return res.json() as Promise<any>;
};

/** 讀取範例的狀態：送出範例的午餐（帳本版本號 7 → 8），再送出設定範例（8 → 9）。 */
async function sendExamples() {
  expect((await postJson("/commit", commitRequest)).status).toBe(200);
  expect((await postJson("/commit", settingsRequest)).status).toBe(200);
}

/** 帳本版本號 version 時的送出：只帶 rows。 */
const sendRows = (ledgerVersion: number, rows: Record<string, unknown[]>) =>
  postJson("/commit", { commitId: crypto.randomUUID(), ledgerVersion, targets: [], rows });

describe("預設的主類別和子類別", () => {
  it("新的 D1 有 13 個預設主類別：支出 9 個、收入 4 個", async () => {
    const { categories } = await read("/categories");
    expect(categories.map((c: { name: string }) => c.name)).toEqual([
      "飲食", "消費", "娛樂", "交通", "生活", "學習", "健康", "數位", "其他",
      "薪水", "買賣", "投資", "其他",
    ]);
    expect(categories.filter((c: { kind: string }) => c.kind === "expense")).toHaveLength(9);
  });

  it("預設的子類別包含 2 個系統子類別，都在支出的其他底下", async () => {
    const { subcategories } = await read("/categories");
    const system = subcategories.filter((s: { is_system: boolean }) => s.is_system);
    expect(system.map((s: { name: string; category_id: string }) => [s.category_id, s.name])).toEqual([
      ["other", "匯兌損益"],
      ["other", "未記錄的現金支出"],
    ]);
  });
});

describe("POST /api/commit：帳戶、主類別、子類別、標籤、品項偏好", () => {
  it("2 次送出修改同一個付款帳戶時，後送出的值留下", async () => {
    const [account] = settingsRequest.rows.payment_accounts;
    expect((await sendRows(7, { payment_accounts: [{ ...account, id: "esun", name: "玉山綜存" }] })).status).toBe(200);
    expect((await sendRows(8, { payment_accounts: [{ ...account, id: "esun", name: "玉山交割", archived: true }] })).status).toBe(200);
    const { ledgerVersion, payment_accounts } = await read("/payment-accounts");
    expect(ledgerVersion).toBe(9);
    expect(payment_accounts.find((a: { id: string }) => a.id === "esun")).toMatchObject({ name: "玉山交割", archived: true });
  });

  it("新增的主類別和底下的子類別可以在同一次送出寫入", async () => {
    await sendExamples();
    const { categories, subcategories } = await read("/categories");
    expect(categories.at(9)).toEqual(settingsRequest.rows.categories[0]);
    expect(subcategories.filter((s: { category_id: string }) => s.category_id === "pet")).toEqual(settingsRequest.rows.subcategories);
  });

  it("交易可以記在同一次送出新增的付款帳戶上", async () => {
    const body = structuredClone(commitRequest) as any;
    body.rows.payment_accounts = settingsRequest.rows.payment_accounts;
    body.rows.postings[1].payment_account_id = "taishin";
    body.rows.monthly_summary[1].payment_account_id = "taishin";
    expect((await postJson("/commit", body)).status).toBe(200);
    const { balances } = await read("/balances");
    expect(balances.find((b: { payment_account_id: string }) => b.payment_account_id === "taishin").amount).toBe(-180);
  });

  /** 從設定範例改出一個格式錯誤的請求（帳本版本號 7）。 */
  const broken = (edit: (rows: any) => void) => {
    const body = structuredClone(settingsRequest) as any;
    body.ledgerVersion = 7;
    edit(body.rows);
    return body;
  };

  const malformed: [string, unknown][] = [
    ["付款帳戶缺少 currency", broken((r) => delete r.payment_accounts[0].currency)],
    ["付款帳戶的 is_cash 的型別不是布林", broken((r) => (r.payment_accounts[0].is_cash = 0))],
    ["付款帳戶有不認得的欄位", broken((r) => (r.payment_accounts[0].balance = 0))],
    ["同一個付款帳戶送 2 次", broken((r) => r.payment_accounts.push({ ...r.payment_accounts[0], name: "台新 2" }))],
    ["主類別的 sort_order 的型別不是整數", broken((r) => (r.categories[0].sort_order = "10"))],
    ["子類別的主類別不存在（外鍵）", broken((r) => (r.subcategories[0].category_id = "no-such-category"))],
    ["子類別的 is_system 的型別不是布林", broken((r) => (r.subcategories[0].is_system = null))],
    ["標籤缺少 name", broken((r) => delete r.tags[0].name)],
    ["品項偏好的子類別不存在（外鍵）", broken((r) => (r.item_preferences[0].subcategory_id = "no-such-subcategory"))],
    ["同一個品項偏好送 2 次", broken((r) => r.item_preferences.push({ ...r.item_preferences[0], hidden: false }))],
  ];

  it.each(malformed)("格式錯誤時回 400，D1 沒有寫入：%s", async (_, body) => {
    const res = await postJson("/commit", body);
    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
    expect(await read("/payment-accounts")).toMatchObject({ ledgerVersion: 7 });
    expect((await read("/tags")).tags.map((t: { id: string }) => t.id)).not.toContain("trip");
  });
});

describe("讀取端點", () => {
  it("付款帳戶的清單符合讀取範例", async () => {
    await sendExamples();
    expect(await read("/payment-accounts")).toEqual(paymentAccounts200);
  });

  it("主類別和子類別的清單符合讀取範例", async () => {
    await sendExamples();
    expect(await read("/categories")).toEqual(categories200);
  });

  it("標籤的清單符合讀取範例", async () => {
    await sendExamples();
    expect(await read("/tags")).toEqual(tags200);
  });

  it("帳戶餘額符合讀取範例：每個付款帳戶的分錄加總，沒有分錄的是 0", async () => {
    await sendExamples();
    expect(await read("/balances")).toEqual(balances200);
  });

  it("軟刪除的交易不計入帳戶餘額", async () => {
    const deleted = structuredClone(commitRequest);
    deleted.rows.transactions[0].deleted_at = "2026-11-11T13:00:00Z" as never;
    expect((await postJson("/commit", deleted)).status).toBe(200);
    const { balances } = await read("/balances");
    expect(balances.find((b: { payment_account_id: string }) => b.payment_account_id === "cash").amount).toBe(0);
  });
});
