import { beforeEach, describe, expect, it } from "vitest";
import commit409 from "../../api-examples/commit-409.json";
import commitRequest from "../../api-examples/commit-request.json";
import { api, errorCode, postJson } from "./helpers";
import { resetLedger } from "./ledger";

// 午餐（A）是送出範例的交易。晚餐（B）和宵夜（C）是這個檔案另外記的交易，內容和 api-examples/commit-409.json 一致。
const LUNCH = commitRequest.targets[0].txId;
const DINNER = "5b2e8c41-7a3d-4f9e-b6c0-1d8e2f4a9c73";
const SNACK = "9a7d3e15-2c4b-4f81-8e6a-0b5c7d9f1e24";

type Tx = (typeof commitRequest.rows.transactions)[number];
type Posting = (typeof commitRequest.rows.postings)[number];
type Target = { txId: string; version: number | null };

const lunch: Tx = commitRequest.rows.transactions[0];

/** 一筆台幣支出的分錄：午餐 +amount、現金 −amount。 */
const postingsOf = (txId: string, amount: number): Posting[] =>
  commitRequest.rows.postings.map((p) => ({ ...p, tx_id: txId, amount: Math.sign(p.amount) * amount }));

const send = (ledgerVersion: number, targets: Target[], transactions: Tx[], postings: Posting[] = []) =>
  postJson("/commit", { commitId: crypto.randomUUID(), ledgerVersion, targets, rows: { transactions, postings } });

/** 交易列的輸入：午餐的輸入換掉品項和金額。 */
const inputOf = (item: string, amount: number) => ({ ...lunch.input, item, amount });

const dinner: Tx = {
  ...lunch,
  id: DINNER,
  item: "晚餐",
  created_at: "2026-11-11T19:00:00Z",
  updated_at: "2026-11-11T19:00:00Z",
  input: inputOf("晚餐", 320),
};

/** 記下午餐（帳本版本號 7 → 8）和晚餐（8 → 9）。 */
async function recordLunchAndDinner() {
  expect((await postJson("/commit", commitRequest)).status).toBe(200);
  expect((await send(8, [{ txId: DINNER, version: null }], [dinner], postingsOf(DINNER, 320))).status).toBe(200);
}

const editedLunch: Tx = { ...lunch, item: "午餐便當", updated_at: "2026-11-12T08:00:00Z", input: inputOf("午餐便當", 200) };
const deletedDinner: Tx = { ...dinner, updated_at: "2026-11-12T08:00:00Z", deleted_at: "2026-11-12T08:00:00Z" as never };

type Listed = { ledgerVersion: number; transactions: { id: string; item: string; version: number; postings: { amount: number }[] }[] };
const month = async (m: string) => (await (await api(`/transactions?month=${m}`)).json()) as Listed;

beforeEach(() => resetLedger(commitRequest.ledgerVersion));

describe("修改和刪除交易", () => {
  it("修改成功時只有目標交易的版本加 1，舊分錄被整組取代", async () => {
    await recordLunchAndDinner();
    const res = await send(9, [{ txId: LUNCH, version: 1 }], [editedLunch], postingsOf(LUNCH, 200));
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual({ ledgerVersion: 10 });
    const { transactions } = await month("2026-11");
    const byId = new Map(transactions.map((t) => [t.id, t]));
    expect(byId.get(LUNCH)).toMatchObject({ item: "午餐便當", version: 2, postings: [{ amount: 200 }, { amount: -200 }] });
    expect(byId.get(DINNER)).toMatchObject({ item: "晚餐", version: 1, postings: [{ amount: 320 }, { amount: -320 }] });
  });

  it("軟刪除的交易不出現在交易列表", async () => {
    await recordLunchAndDinner();
    expect((await send(9, [{ txId: DINNER, version: 1 }], [deletedDinner])).status).toBe(200);
    const after = await month("2026-11");
    expect(after.ledgerVersion).toBe(10);
    expect(after.transactions.map((t) => t.id)).toEqual([LUNCH]);
  });

  it("帳本版本號過期時回 409，帶回每筆目標交易現在的版本和完整內容，已刪除的交易有 deleted_at", async () => {
    await recordLunchAndDinner();
    // 另一台裝置在帳本版本號 9 改了午餐、刪了晚餐。
    const other = await send(
      9,
      [{ txId: LUNCH, version: 1 }, { txId: DINNER, version: 1 }],
      [editedLunch, deletedDinner],
      postingsOf(LUNCH, 200),
    );
    expect(other.status).toBe(200);
    // 這台裝置也在帳本版本號 9 改了這 2 筆，又新增一筆宵夜。
    const snack: Tx = { ...lunch, id: SNACK, item: "宵夜" };
    const res = await send(
      9,
      [{ txId: LUNCH, version: 1 }, { txId: DINNER, version: 1 }, { txId: SNACK, version: null }],
      [{ ...lunch, item: "牛肉麵" }, { ...dinner, item: "火鍋" }, snack],
      [...postingsOf(LUNCH, 250), ...postingsOf(DINNER, 600), ...postingsOf(SNACK, 90)],
    );
    expect(res.status).toBe(409);
    expect(await res.json()).toEqual(commit409);
    expect((await month("2026-11")).transactions.map((t) => [t.item, t.version])).toEqual([["午餐便當", 2]]);
  });

  it("用 409 帶回的帳本版本號和交易版本重送時寫入", async () => {
    await recordLunchAndDinner();
    expect((await send(9, [{ txId: LUNCH, version: 1 }], [editedLunch], postingsOf(LUNCH, 200))).status).toBe(200);
    const stale = await send(9, [{ txId: LUNCH, version: 1 }], [{ ...lunch, item: "牛肉麵" }], postingsOf(LUNCH, 250));
    expect(stale.status).toBe(409);
    const { ledgerVersion, transactions } = (await stale.json()) as { ledgerVersion: number; transactions: { version: number }[] };
    const res = await send(ledgerVersion, [{ txId: LUNCH, version: transactions[0].version }], [{ ...lunch, item: "牛肉麵" }], postingsOf(LUNCH, 250));
    expect(res.status).toBe(200);
    expect((await month("2026-11")).transactions.find((t) => t.id === LUNCH)).toMatchObject({ item: "牛肉麵", version: 3 });
  });

  it("帶同一個帳本版本號的 2 個送出同時抵達時，只有一個寫入", async () => {
    await recordLunchAndDinner();
    const statuses = await Promise.all([
      send(9, [{ txId: LUNCH, version: 1 }], [editedLunch], postingsOf(LUNCH, 200)).then((r) => r.status),
      send(9, [{ txId: LUNCH, version: 1 }], [{ ...lunch, item: "牛肉麵" }], postingsOf(LUNCH, 250)).then((r) => r.status),
    ]);
    expect(statuses.sort()).toEqual([200, 409]);
    const after = await month("2026-11");
    expect(after.ledgerVersion).toBe(10);
    expect(after.transactions.find((t) => t.id === LUNCH)?.version).toBe(2);
  });

  it("目標交易的版本和 D1 不同、帳本版本號卻一致時回 400，D1 沒有寫入", async () => {
    await recordLunchAndDinner();
    const res = await send(9, [{ txId: LUNCH, version: 5 }], [editedLunch], postingsOf(LUNCH, 200));
    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
    const after = await month("2026-11");
    expect(after.ledgerVersion).toBe(9);
    expect(after.transactions.find((t) => t.id === LUNCH)).toMatchObject({ item: "午餐", version: 1 });
  });

  it("修改不存在的交易時回 400，D1 沒有寫入", async () => {
    await recordLunchAndDinner();
    const ghost = crypto.randomUUID();
    const res = await send(9, [{ txId: ghost, version: 1 }], [{ ...lunch, id: ghost }]);
    expect(res.status).toBe(400);
    expect((await month("2026-11")).ledgerVersion).toBe(9);
  });
});
