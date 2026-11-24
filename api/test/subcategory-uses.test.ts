import { beforeEach, describe, expect, it } from "vitest";
import commitRequest from "../../api-examples/commit-request.json";
import subcategoryUses200 from "../../api-examples/subcategory-uses-200.json";
import { api, errorCode, postJson } from "./helpers";
import { resetLedger } from "./ledger";

beforeEach(() => resetLedger(commitRequest.ledgerVersion));

type Use = {
  kind?: "expense" | "income" | "transfer";
  subcategory?: string;
  date: string;
  deleted?: boolean;
};

function rowsOf(use: Use) {
  const id = crypto.randomUUID();
  const kind = use.kind ?? "expense";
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
  const base = { kind, date: use.date, item: "", merchantId: "", note: "" };
  let input: Record<string, unknown>;
  let postings;
  if (kind === "transfer") {
    input = { ...base, fromAccountId: "esun", toAccountId: "cash", amount: 100_000, toAmount: 0 };
    postings = [posting("cash", null, 100), posting("esun", null, -100)];
  } else {
    const subcategory = use.subcategory ?? (kind === "income" ? "salary" : "lunch");
    const sign = kind === "income" ? 1 : -1;
    input = {
      ...base,
      subcategoryId: subcategory,
      paymentAccountId: "cash",
      ...(kind === "expense" ? { paymentMethod: "cash" } : {}),
      amount: 100_000,
      currency: "TWD",
      marketRate: null,
    };
    postings = [posting(null, subcategory, -sign * 100), posting("cash", null, sign * 100)];
  }
  return {
    id,
    transaction: {
      id,
      kind,
      date: use.date,
      item: "",
      merchant_id: null,
      note: null,
      payment_method: kind === "expense" ? "cash" : null,
      created_at: stamp,
      updated_at: stamp,
      deleted_at: use.deleted ? stamp : null,
      actual_amount: null,
      input,
      pending_fill: false,
    },
    postings,
  };
}

async function record(...uses: Use[]) {
  const { ledgerVersion } = (await (await api("/payment-accounts")).json()) as { ledgerVersion: number };
  const rows = uses.map(rowsOf);
  const res = await postJson("/commit", {
    commitId: crypto.randomUUID(),
    ledgerVersion,
    targets: rows.map((r) => ({ txId: r.id, version: null })),
    rows: { transactions: rows.map((r) => r.transaction), postings: rows.flatMap((r) => r.postings) },
  });
  expect(res.status, await res.clone().text()).toBe(200);
}

type Uses = { ledgerVersion: number; counts: Record<string, number> };

const uses = async (since: string) => {
  const res = await api(`/subcategory-uses?since=${since}`);
  expect(res.status).toBe(200);
  return (await res.json()) as Uses;
};

describe("GET /api/subcategory-uses", () => {
  it("回應符合讀取範例", async () => {
    expect((await postJson("/commit", commitRequest)).status).toBe(200);
    await record(
      { subcategory: "lunch", date: "2026-11-05" },
      { subcategory: "lunch", date: "2026-11-06" },
      { subcategory: "breakfast", date: "2026-11-07" },
      { kind: "income", subcategory: "salary", date: "2026-11-05" },
    );
    expect(await uses("2026-08-15")).toEqual(subcategoryUses200);
  });

  it("起算日當天的交易算，前一天的不算", async () => {
    await record({ date: "2026-08-14" }, { date: "2026-08-15" }, { date: "2026-11-01" });
    expect((await uses("2026-08-15")).counts).toEqual({ lunch: 2 });
  });

  it("刪除的交易不算", async () => {
    await record({ date: "2026-11-01" }, { date: "2026-11-02", deleted: true }, { subcategory: "dinner", date: "2026-11-02", deleted: true });
    expect((await uses("2026-08-15")).counts).toEqual({ lunch: 1 });
  });

  it("轉帳不算", async () => {
    await record({ kind: "transfer", date: "2026-11-01" });
    expect((await uses("2026-08-15")).counts).toEqual({});
  });

  it("支出和收入各算 1 次", async () => {
    await record({ date: "2026-11-01" }, { kind: "income", date: "2026-11-01" });
    expect((await uses("2026-08-15")).counts).toEqual({ lunch: 1, salary: 1 });
  });

  it("起算日格式不對時回 400", async () => {
    for (const query of ["", "since=2026-8-15", "since="]) {
      const res = await api(`/subcategory-uses?${query}`);
      expect(res.status, query).toBe(400);
      expect(await errorCode(res)).toBe("VALIDATION_ERROR");
    }
  });
});
