import { beforeEach, describe, expect, it } from "vitest";
import commitRequest from "../../api-examples/commit-request.json";
import merchantTagUses200 from "../../api-examples/merchant-tag-uses-200.json";
import { api, postJson } from "./helpers";
import { resetLedger } from "./ledger";

beforeEach(() => resetLedger(commitRequest.ledgerVersion));

const MERCHANTS = ["seven", "family"].map((id) => ({
  id,
  name: id,
  last_subcategory_id: null,
  last_payment_account_id: null,
  last_item: null,
}));

const TAGS = ["trip", "work"].map((id) => ({ id, name: id }));

type Use = { merchant?: string; tags?: string[]; date: string; deleted?: boolean };

function rowsOf(use: Use) {
  const id = crypto.randomUUID();
  const stamp = `${use.date}T04:00:00Z`;
  const posting = (payment_account_id: string | null, subcategory_id: string | null, amount: number) => ({
    tx_id: id,
    payment_account_id,
    subcategory_id,
    amount,
    orig_currency: null,
    orig_amount: null,
    fx_rate: null,
    is_estimate: false,
  });
  return {
    id,
    transaction: {
      id,
      kind: "expense",
      date: use.date,
      item: "",
      merchant_id: use.merchant ?? null,
      note: null,
      payment_method: "cash",
      created_at: stamp,
      updated_at: stamp,
      deleted_at: use.deleted ? stamp : null,
      actual_amount: null,
      input: {
        kind: "expense",
        date: use.date,
        item: "",
        merchantId: use.merchant ?? "",
        note: "",
        subcategoryId: "lunch",
        paymentAccountId: "cash",
        paymentMethod: "cash",
        amount: 100_000,
        currency: "TWD",
        marketRate: null,
        ...(use.tags ? { tagIds: use.tags } : {}),
      },
      pending_fill: false,
    },
    postings: [posting(null, "lunch", 100_000), posting("cash", null, -100_000)],
  };
}

async function record(...uses: Use[]) {
  const { ledgerVersion } = (await (await api("/payment-accounts")).json()) as { ledgerVersion: number };
  const rows = uses.map(rowsOf);
  const res = await postJson("/commit", {
    commitId: crypto.randomUUID(),
    ledgerVersion,
    targets: rows.map((r) => ({ txId: r.id, version: null })),
    rows: {
      merchants: MERCHANTS,
      tags: TAGS,
      transactions: rows.map((r) => r.transaction),
      postings: rows.flatMap((r) => r.postings),
    },
  });
  expect(res.status, await res.clone().text()).toBe(200);
}

type Uses = { counts: Record<string, number>; last_created_at: Record<string, string> };
type Body = { ledgerVersion: number; merchants: Uses; tags: Uses };

const uses = async () => {
  const res = await api("/merchant-tag-uses");
  expect(res.status).toBe(200);
  return (await res.json()) as Body;
};

describe("GET /api/merchant-tag-uses", () => {
  it("回應符合讀取範例", async () => {
    await record(
      { merchant: "seven", tags: ["trip"], date: "2026-11-05" },
      { merchant: "seven", date: "2026-11-07" },
      { merchant: "family", tags: ["trip", "work"], date: "2026-11-06" },
    );
    expect(await uses()).toEqual(merchantTagUses200);
  });

  it("使用次數算全部期間，100 天前的交易也算", async () => {
    await record(
      { merchant: "seven", tags: ["trip"], date: "2025-03-01" },
      { merchant: "seven", tags: ["trip"], date: "2026-08-04" },
      { merchant: "seven", tags: ["trip"], date: "2026-11-01" },
    );
    const got = await uses();
    expect(got.merchants.counts).toEqual({ seven: 3 });
    expect(got.tags.counts).toEqual({ trip: 3 });
  });

  it("最後使用是建立時間最晚的交易", async () => {
    await record(
      { merchant: "seven", tags: ["trip"], date: "2026-11-03" },
      { merchant: "seven", tags: ["trip"], date: "2026-11-01" },
    );
    const got = await uses();
    expect(got.merchants.last_created_at).toEqual({ seven: "2026-11-03T04:00:00Z" });
    expect(got.tags.last_created_at).toEqual({ trip: "2026-11-03T04:00:00Z" });
  });

  it("刪除的交易不算", async () => {
    await record(
      { merchant: "seven", tags: ["trip"], date: "2026-11-01" },
      { merchant: "seven", tags: ["trip"], date: "2026-11-02", deleted: true },
      { merchant: "family", tags: ["work"], date: "2026-11-02", deleted: true },
    );
    const got = await uses();
    expect(got.merchants.counts).toEqual({ seven: 1 });
    expect(got.tags.counts).toEqual({ trip: 1 });
  });

  it("1 筆交易貼 2 個標籤時，2 個標籤各算 1 次", async () => {
    await record({ tags: ["trip", "work"], date: "2026-11-01" });
    expect((await uses()).tags.counts).toEqual({ trip: 1, work: 1 });
  });

  it("沒有店家和標籤的交易不算", async () => {
    await record({ date: "2026-11-01" });
    const got = await uses();
    expect(got.merchants.counts).toEqual({});
    expect(got.tags.counts).toEqual({});
  });
});
