import { beforeEach, describe, expect, it } from "vitest";
import estimateFillRequest from "../../api-examples/commit-request-estimate-fill.json";
import estimateRequest from "../../api-examples/commit-request-estimate.json";
import estimateTransactions200 from "../../api-examples/estimate-transactions-200.json";
import { api, postJson } from "./helpers";
import { resetLedger } from "./ledger";

const RAMEN = estimateRequest.targets[0].txId;

beforeEach(() => resetLedger(estimateRequest.ledgerVersion));

const read = async (path: string) => {
  const res = await api(path);
  expect(res.status, path).toBe(200);
  return res.json() as Promise<any>;
};

const send = async (body: unknown) => {
  const res = await postJson("/commit", body);
  expect(res.status, await res.clone().text()).toBe(200);
};

describe("GET /api/estimate-transactions", () => {
  it("仍是估算金額的交易的讀取符合讀取範例：還沒補算的估算，每筆帶全部分錄", async () => {
    await send(estimateRequest);
    expect(await read("/estimate-transactions")).toEqual(estimateTransactions200);
  });

  it("補算寫回後，交易不再出現在這個讀取中，版本不變", async () => {
    await send(estimateRequest);
    await send(estimateFillRequest);
    expect(await read("/estimate-transactions")).toEqual({ ledgerVersion: 9, transactions: [] });
    const { transactions } = await read("/transactions?month=2026-11");
    expect(transactions.find((t: { id: string }) => t.id === RAMEN)).toMatchObject({
      version: 1,
      updated_at: estimateRequest.rows.transactions[0].updated_at,
      pending_fill: false,
      input: { marketRate: 21340000 },
      postings: [
        { amount: 384_120, fx_rate: 21340000, is_estimate: true },
        { amount: -384_120, fx_rate: 21340000, is_estimate: true },
      ],
    });
  });

  it("刪除的交易不在結果中：刪除的交易不補算", async () => {
    await send(estimateRequest);
    const deleted = structuredClone(estimateRequest);
    deleted.commitId = crypto.randomUUID();
    deleted.ledgerVersion = 8;
    deleted.targets = [{ txId: RAMEN, version: 1 as never }];
    deleted.rows.transactions[0].deleted_at = "2026-11-12T08:00:00Z" as never;
    deleted.rows.postings = [];
    deleted.rows.audit_log = [];
    await send(deleted);
    expect(await read("/estimate-transactions")).toEqual({ ledgerVersion: 9, transactions: [] });
  });

  it("只照交易列的待補算欄位篩選，不看分錄", async () => {
    const notFlagged = structuredClone(estimateRequest);
    notFlagged.rows.transactions[0].pending_fill = false;
    await send(notFlagged);
    expect(await read("/estimate-transactions")).toEqual({ ledgerVersion: 8, transactions: [] });
  });

  it("待補算是 true 的交易在結果中", async () => {
    const flagged = structuredClone(estimateFillRequest);
    flagged.ledgerVersion = 7;
    flagged.targets = [{ txId: RAMEN, version: null }] as never;
    flagged.rows.transactions[0].pending_fill = true;
    await send(flagged);
    const { transactions } = await read("/estimate-transactions");
    expect(transactions.map((t: { id: string }) => t.id)).toEqual([RAMEN]);
  });

  it("台幣交易和已經有匯率的估算不在結果中", async () => {
    const filled = structuredClone(estimateFillRequest);
    filled.ledgerVersion = 7;
    filled.targets = [{ txId: RAMEN, version: null }] as never;
    await send(filled);
    expect(await read("/estimate-transactions")).toEqual({ ledgerVersion: 8, transactions: [] });
  });
});
