import { beforeEach, describe, expect, it } from "vitest";
import fxCascadeRequest from "../../api-examples/commit-request-fx-cascade.json";
import fxRequest from "../../api-examples/commit-request-fx.json";
import fxTransactions200 from "../../api-examples/fx-transactions-200.json";
import { api, errorCode, postJson } from "./helpers";
import { resetLedger } from "./ledger";

// 外幣的送出範例（rules/fx_example_test.go 由 Go 規則套件產生）：
// 1. commit-request-fx.json：新增現金（JPY），付 1,000 日圓的拉麵，依市場匯率估算成 213（帳本版本號 7 → 8）。
// 2. commit-request-fx-cascade.json：補記更早的兌換，拉麵成為連帶交易，改依換匯成本算成 290（8 → 9）。
const RAMEN = fxRequest.targets[0].txId;
const EXCHANGE = fxCascadeRequest.targets[0].txId;

beforeEach(() => resetLedger(fxRequest.ledgerVersion));

const read = async (path: string) => {
  const res = await api(path);
  expect(res.status, path).toBe(200);
  return res.json() as Promise<any>;
};

async function sendExamples() {
  for (const body of [fxRequest, fxCascadeRequest]) {
    const res = await postJson("/commit", body);
    expect(res.status, await res.clone().text()).toBe(200);
  }
}

type Cascade = typeof fxCascadeRequest;
const cascadeWith = (change: (body: Cascade) => void) => {
  const body = structuredClone(fxCascadeRequest);
  change(body);
  return body;
};

describe("連帶交易", () => {
  it("寫入連帶交易時，連帶交易的版本不變，分錄換成重算後的", async () => {
    await sendExamples();
    const { ledgerVersion, transactions } = await read("/transactions?month=2026-11");
    expect(ledgerVersion).toBe(9);
    const byId = new Map(transactions.map((t: { id: string }) => [t.id, t]));
    expect(byId.get(RAMEN)).toMatchObject({ version: 1, postings: [{ amount: 290, is_estimate: false }, { amount: -290 }] });
    expect(byId.get(EXCHANGE)).toMatchObject({ version: 1 });
  });

  it("連帶交易的交易列只表示它是連帶交易：Worker 不改它的欄位", async () => {
    expect((await postJson("/commit", fxRequest)).status).toBe(200);
    const body = cascadeWith((b) => (b.rows.transactions[1].item = "被改掉的拉麵"));
    expect((await postJson("/commit", body)).status).toBe(200);
    const { transactions } = await read("/transactions?month=2026-11");
    expect(transactions.find((t: { id: string }) => t.id === RAMEN)).toMatchObject({ item: "拉麵", version: 1 });
  });

  it("連帶交易只改輸入的 JSON 和待補算：版本、updated_at 和其他欄位不變", async () => {
    expect((await postJson("/commit", fxRequest)).status).toBe(200);
    const before = (await read("/transactions?month=2026-11")).transactions.find((t: { id: string }) => t.id === RAMEN);
    const input = { ...fxRequest.rows.transactions[0].input, note: "連帶交易寫入的輸入" };
    const body = cascadeWith((b) => {
      const row = b.rows.transactions[1];
      row.input = input as never;
      row.pending_fill = true;
      row.updated_at = "2027-01-01T00:00:00Z";
      row.item = "被改掉的拉麵";
    });
    expect((await postJson("/commit", body)).status).toBe(200);
    const after = (await read("/transactions?month=2026-11")).transactions.find((t: { id: string }) => t.id === RAMEN);
    expect(after).toMatchObject({ input, pending_fill: true, version: before.version, updated_at: before.updated_at, item: before.item });
  });

  it("連帶交易不存在時回 400，D1 沒有寫入", async () => {
    expect((await postJson("/commit", fxRequest)).status).toBe(200);
    const ghost = crypto.randomUUID();
    const body = cascadeWith((b) => {
      b.rows.transactions[1].id = ghost;
      for (const p of b.rows.postings) if (p.tx_id === RAMEN) p.tx_id = ghost;
      for (const a of b.rows.audit_log) if (a.tx_id === RAMEN) a.tx_id = ghost;
    });
    const res = await postJson("/commit", body);
    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
    expect((await read("/transactions?month=2026-11")).ledgerVersion).toBe(8);
  });

  it("連帶交易已經刪除時回 400，D1 沒有寫入", async () => {
    expect((await postJson("/commit", fxRequest)).status).toBe(200);
    const deleted = structuredClone(fxRequest);
    deleted.commitId = crypto.randomUUID();
    deleted.ledgerVersion = 8;
    deleted.targets = [{ txId: RAMEN, version: 1 as never }];
    deleted.rows.transactions[0].deleted_at = "2026-11-12T08:00:00Z" as never;
    deleted.rows.postings = [];
    deleted.rows.audit_log = [];
    deleted.rows.payment_accounts = [];
    expect((await postJson("/commit", deleted)).status).toBe(200);
    const res = await postJson("/commit", cascadeWith((b) => (b.ledgerVersion = 9)));
    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
  });

  it("連帶交易的交易列有 deleted_at 時回 400：連帶交易不能刪除", async () => {
    expect((await postJson("/commit", fxRequest)).status).toBe(200);
    const res = await postJson("/commit", cascadeWith((b) => (b.rows.transactions[1].deleted_at = "2026-11-12T09:00:00Z" as never)));
    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
  });
});

describe("GET /api/fx-transactions", () => {
  it("外幣交易的讀取符合讀取範例：這個幣別外幣帳戶上沒有刪除的交易，每筆帶全部分錄", async () => {
    await sendExamples();
    expect(await read("/fx-transactions?currency=JPY")).toEqual(fxTransactions200);
  });

  it("別的幣別的交易不在結果中", async () => {
    await sendExamples();
    expect(await read("/fx-transactions?currency=USD")).toEqual({ ledgerVersion: 9, transactions: [] });
  });

  it("幣別不是 3 個大寫英文字母或是台幣時回 400", async () => {
    for (const currency of ["", "jpy", "JPYX", "TWD"]) {
      const res = await api(`/fx-transactions?currency=${currency}`);
      expect(res.status, currency).toBe(400);
      expect(await errorCode(res)).toBe("VALIDATION_ERROR");
    }
  });
});

describe("fx_rate", () => {
  // fx_rate 是 × 10^8 的整數，D1 沿用 REAL 欄位存它（#211）。讀回時 JSON 不能變成 29000000.0 之類的小數。
  it("讀回的 fx_rate 是整數，JSON 中沒有小數點", async () => {
    await sendExamples();
    const res = await api("/transactions?month=2026-11");
    expect(res.status).toBe(200);
    const text = await res.text();
    const rates = [...text.matchAll(/"fx_rate":([^,}]+)/g)].map((m) => m[1]);
    expect(rates.filter((r) => r !== "null").length).toBeGreaterThan(0);
    for (const r of rates) expect(r).toMatch(/^(null|\d+)$/);
    expect(text).toContain('"fx_rate":29000000');
  });
});
