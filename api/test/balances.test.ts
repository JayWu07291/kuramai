import { beforeEach, describe, expect, it } from "vitest";
import balances200 from "../../api-examples/balances-200.json";
import commitRequest from "../../api-examples/commit-request.json";
import estimateRequest from "../../api-examples/commit-request-estimate.json";
import fxCascadeRequest from "../../api-examples/commit-request-fx-cascade.json";
import fxRequest from "../../api-examples/commit-request-fx.json";
import { api, postJson } from "./helpers";
import { resetLedger } from "./ledger";
import { summaryOf } from "./summary";

// 帳戶餘額是那個帳戶全部月份的月彙總加總（ADR-0010）：讀餘額不掃描分錄。

beforeEach(() => resetLedger(commitRequest.ledgerVersion));

const read = async (path: string) => {
  const res = await api(path);
  expect(res.status, path).toBe(200);
  return res.json() as Promise<any>;
};

const send = async (body: unknown) => {
  const res = await postJson("/commit", body);
  expect(res.status, await res.clone().text()).toBe(200);
};

type Balance = { payment_account_id: string; amount: number; orig_amount?: number };
type Exported = {
  transactions: { deleted_at: string | null; postings: { payment_account_id: string | null; amount: number; orig_currency: string | null; orig_amount: number | null }[] }[];
  payment_accounts: { id: string; currency: string }[];
};

/** 從匯出的全部分錄算出每個付款帳戶的餘額：沒有刪除的交易的分錄加總，外幣帳戶加上帳戶幣別的原幣金額加總。 */
async function balancesFromPostings(): Promise<Balance[]> {
  const { transactions, payment_accounts } = (await read("/export")) as Exported;
  const postings = transactions.filter((t) => !t.deleted_at).flatMap((t) => t.postings);
  return payment_accounts.map(({ id, currency }) => {
    const mine = postings.filter((p) => p.payment_account_id === id);
    const amount = mine.reduce((sum, p) => sum + p.amount, 0);
    if (currency === "TWD") return { payment_account_id: id, amount };
    const orig_amount = mine.filter((p) => p.orig_currency === currency).reduce((sum, p) => sum + (p.orig_amount ?? 0), 0);
    return { payment_account_id: id, amount, orig_amount };
  });
}

describe("GET /api/balances", () => {
  it("符合讀取範例：外幣帳戶多 1 個原幣餘額", async () => {
    await send(fxRequest);
    await send(fxCascadeRequest);
    expect(await read("/balances")).toEqual(balances200);
  });

  it("每個付款帳戶的餘額等於分錄的加總，沒有分錄的是 0", async () => {
    await send(fxRequest);
    const cascade = structuredClone(fxCascadeRequest);
    cascade.rows.transactions[0].date = "2026-10-10";
    await send(cascade);
    const { balances } = await read("/balances");
    expect(balances).toEqual(await balancesFromPostings());
    expect(balances.find((b: Balance) => b.payment_account_id === "cash")).toEqual({ payment_account_id: "cash", amount: 0 });
  });

  it("台幣帳戶上帶原幣金額的分錄不計入原幣餘額", async () => {
    await send(estimateRequest);
    const { balances } = await read("/balances");
    expect(balances.find((b: Balance) => b.payment_account_id === "esun")).toEqual({ payment_account_id: "esun", amount: 0 });
    const esun = (await summaryOf("2026-11")).find((c) => c.payment_account_id === "esun");
    expect(esun?.orig_amount).toBeNull();
  });

  it("軟刪除的交易不計入帳戶餘額", async () => {
    const deleted = structuredClone(commitRequest);
    deleted.rows.transactions[0].deleted_at = "2026-11-11T13:00:00Z" as never;
    await send(deleted);
    const { balances } = await read("/balances");
    expect(balances.find((b: Balance) => b.payment_account_id === "cash").amount).toBe(0);
  });
});
