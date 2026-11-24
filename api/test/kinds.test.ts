import { beforeEach, describe, expect, it } from "vitest";
import commitRequest from "../../api-examples/commit-request.json";
import { api, postJson } from "./helpers";
import { resetLedger } from "./ledger";
import { expectSummaryIsSumOfPostings } from "./summary";

beforeEach(() => resetLedger(commitRequest.ledgerVersion));

type Posting = { payment_account_id: string | null; subcategory_id: string | null; amount: number };

const SALARY = "5b2e8c41-7d3a-4e9f-b6c0-1a8d2f7e9c53";
const WITHDRAW = "9a4c1f7e-2b6d-4e8a-8c3f-6d1e0b5a7f92";

type Tx = { id: string; kind: string; date: string; item: string; payment_method: string | null; input: Record<string, unknown> };

function commitOf(tx: Tx, postings: Posting[]) {
  const stamp = `${tx.date}T09:00:00Z`;
  const full = (p: Posting) => ({ tx_id: tx.id, ...p, orig_currency: null, orig_amount: null, fx_rate: null, is_estimate: false });
  return {
    commitId: crypto.randomUUID(),
    ledgerVersion: commitRequest.ledgerVersion,
    targets: [{ txId: tx.id, version: null }],
    rows: {
      transactions: [
        { ...tx, merchant_id: null, note: null, created_at: stamp, updated_at: stamp, deleted_at: null, actual_amount: null, pending_fill: false },
      ],
      postings: postings.map(full),
      audit_log: [
        { tx_id: tx.id, field: "kind", old_value: null, new_value: JSON.stringify(tx.kind), reason: "新增", actor: "iphone", created_at: stamp },
      ],
    },
  };
}

const kinds = [
  {
    name: "收入：存入帳戶 +金額、收入子類別 −金額，沒有付款方式",
    tx: {
      id: SALARY,
      kind: "income",
      date: "2026-11-05",
      item: "十月薪資",
      payment_method: null,
      input: { kind: "income", date: "2026-11-05", item: "十月薪資", merchantId: "", note: "", subcategoryId: "salary", paymentAccountId: "esun", amount: 30_000_000, currency: "TWD" },
    },
    postings: [
      { payment_account_id: "esun", subcategory_id: null, amount: 30_000_000 },
      { payment_account_id: null, subcategory_id: "salary", amount: -30_000_000 },
    ],
  },
  {
    name: "轉帳：轉入帳戶 +金額、轉出帳戶 −金額，沒有子類別和付款方式",
    tx: {
      id: WITHDRAW,
      kind: "transfer",
      date: "2026-11-08",
      item: "ATM 提款",
      payment_method: null,
      input: { kind: "transfer", date: "2026-11-08", item: "ATM 提款", merchantId: "", note: "", fromAccountId: "esun", toAccountId: "cash", amount: 3_000_000, toAmount: 0 },
    },
    postings: [
      { payment_account_id: "cash", subcategory_id: null, amount: 3_000_000 },
      { payment_account_id: "esun", subcategory_id: null, amount: -3_000_000 },
    ],
  },
];

describe.each(kinds)("$name", ({ tx, postings }) => {
  it("送出後寫入，交易列表讀回同樣的交易和分錄", async () => {
    const res = await postJson("/commit", commitOf(tx, postings));
    expect(res.status).toBe(200);
    const listed = await (await api(`/transactions?month=${tx.date.slice(0, 7)}`)).json();
    expect(listed).toEqual({
      ledgerVersion: commitRequest.ledgerVersion + 1,
      transactions: [
        {
          ...tx,
          merchant_id: null,
          note: null,
          version: 1,
          created_at: `${tx.date}T09:00:00Z`,
          updated_at: `${tx.date}T09:00:00Z`,
          actual_amount: null,
          pending_fill: false,
          postings: postings.map((p) => ({ ...p, orig_currency: null, orig_amount: null, fx_rate: null, is_estimate: false })),
        },
      ],
    });
  });

  it("月彙總等於分錄的加總", async () => {
    expect((await postJson("/commit", commitOf(tx, postings))).status).toBe(200);
    await expectSummaryIsSumOfPostings(tx.date.slice(0, 7));
  });
});
