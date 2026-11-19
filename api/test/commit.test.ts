import { beforeEach, describe, expect, it } from "vitest";
import commit200 from "../../api-examples/commit-200.json";
import commit409 from "../../api-examples/commit-409.json";
import commitRequest from "../../api-examples/commit-request.json";
import transactions200 from "../../api-examples/transactions-200.json";
import { api, errorCode, postJson } from "./helpers";
import { resetLedger } from "./ledger";

/** 範例的帳本版本號是 7：把 D1 設成讀取範例時的狀態。 */
beforeEach(() => resetLedger(commitRequest.ledgerVersion));

/** 用讀取端點看 D1 現在的內容：送出被擋下時，帳本版本號和列表都不變。 */
const month = async (m: string) => (await api(`/transactions?month=${m}`)).json();

describe("POST /api/commit", () => {
  it("帳本版本號一致時寫入，回 200 和加 1 後的帳本版本號", async () => {
    const res = await postJson("/commit", commitRequest);
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual(commit200);
  });

  it("帳本版本號過期時回 409 和目前的帳本版本號，新增的目標交易不帶內容，D1 沒有寫入", async () => {
    await resetLedger(9);
    const res = await postJson("/commit", commitRequest);
    expect(res.status).toBe(409);
    expect(await res.json()).toEqual({ error: commit409.error, ledgerVersion: 9, transactions: [] });
    expect(await month("2026-11")).toEqual({ ledgerVersion: 9, transactions: [] });
  });

  /** 從送出範例改出一個格式錯誤的請求。 */
  const broken = (edit: (body: any) => void) => {
    const body = structuredClone(commitRequest) as any;
    edit(body);
    return body;
  };

  const malformed: [string, unknown][] = [
    ["請求不是物件", []],
    ["ledgerVersion 的型別不是整數", broken((b) => (b.ledgerVersion = "7"))],
    ["缺少必填的 commitId", broken((b) => delete b.commitId)],
    ["commitId 不是 UUID", broken((b) => (b.commitId = "not-a-uuid"))],
    ["targets 的 version 的型別不是整數或 null", broken((b) => (b.targets[0].version = "1"))],
    ["rows 有不認得的資料表", broken((b) => (b.rows.budgets = []))],
    ["交易缺少必填的 item", broken((b) => delete b.rows.transactions[0].item)],
    ["交易有不認得的欄位", broken((b) => (b.rows.transactions[0].version = 3))],
    ["交易有和 Object 原型同名的欄位", broken((b) => (b.rows.transactions[0].toString = "x"))],
    ["交易日不是 YYYY-MM-DD", broken((b) => (b.rows.transactions[0].date = "2026/11/11"))],
    // 輸入只檢查是 JSON 物件，內容由 Go 規則套件負責（ADR-0013）。
    ["交易的輸入是 JSON 字串，不是物件", broken((b) => (b.rows.transactions[0].input = JSON.stringify(b.rows.transactions[0].input)))],
    ["交易的輸入是陣列", broken((b) => (b.rows.transactions[0].input = []))],
    ["交易的輸入是 null", broken((b) => (b.rows.transactions[0].input = null))],
    ["交易的待補算的型別不是布林", broken((b) => (b.rows.transactions[0].pending_fill = 0))],
    ["分錄的金額的型別不是整數", broken((b) => (b.rows.postings[0].amount = 180.5))],
    ["分錄的 fx_rate 不是整數：匯率是 × 10^8 的整數", broken((b) => (b.rows.postings[0].fx_rate = 0.2134))],
    ["分錄的 is_estimate 的型別不是布林", broken((b) => (b.rows.postings[0].is_estimate = 0))],
    ["分錄的子類別不存在（外鍵）", broken((b) => (b.rows.postings[0].subcategory_id = "no-such-subcategory"))],
    ["分錄的付款帳戶不存在（外鍵）", broken((b) => (b.rows.postings[1].payment_account_id = "no-such-account"))],
    ["分錄的交易不在這次送出", broken((b) => (b.rows.postings[0].tx_id = crypto.randomUUID()))],
    ["不在 targets 的交易列是連帶交易，但交易不存在", broken((b) => (b.targets = []))],
    ["稽核紀錄缺少必填的 reason", broken((b) => delete b.rows.audit_log[0].reason)],
    ["稽核紀錄的 new_value 的型別不是字串或 null", broken((b) => (b.rows.audit_log[0].new_value = 180))],
    ["稽核紀錄有不認得的欄位", broken((b) => (b.rows.audit_log[0].id = 1))],
    ["稽核紀錄的交易不在這次送出", broken((b) => (b.rows.audit_log[0].tx_id = crypto.randomUUID()))],
    ["目標交易沒有交易列", broken((b) => b.targets.push({ txId: crypto.randomUUID(), version: null }))],
    // 月彙總由 Worker 從分錄加總（ADR-0010），不由送出寫入。
    ["rows 帶月彙總", broken((b) => (b.rows.monthly_summary = [{ month: "2026-11", payment_account_id: "cash", subcategory_id: null, amount: -180 }]))],
  ];

  it("分錄的交易不是這次送出的目標交易時回 400，那筆交易的分錄不變", async () => {
    expect((await postJson("/commit", commitRequest)).status).toBe(200);
    const existing = commitRequest.targets[0].txId;
    const other = broken((b) => {
      const txId = crypto.randomUUID();
      b.commitId = crypto.randomUUID();
      b.ledgerVersion = 8;
      b.targets = [{ txId, version: null }];
      b.rows.transactions[0].id = txId;
      for (const p of b.rows.postings) {
        p.tx_id = existing;
        p.amount *= 1000;
      }
    });
    const res = await postJson("/commit", other);
    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
    expect(await month("2026-11")).toEqual(transactions200);
  });

  it("新增的交易 id 已經存在時回 400（UNIQUE），原本的交易和帳本版本號不變", async () => {
    expect((await postJson("/commit", commitRequest)).status).toBe(200);
    const again = broken((b) => {
      b.commitId = crypto.randomUUID();
      b.ledgerVersion = 8;
      b.rows.transactions[0].item = "被覆蓋的午餐";
    });
    const res = await postJson("/commit", again);
    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
    const after = (await month("2026-11")) as { ledgerVersion: number; transactions: { item: string }[] };
    expect(after.ledgerVersion).toBe(8);
    expect(after.transactions.map((t) => t.item)).toEqual(["午餐"]);
  });

  it.each(malformed)("格式錯誤時回 400，D1 沒有寫入：%s", async (_, body) => {
    const res = await postJson("/commit", body);
    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
    expect(await month("2026-11")).toEqual({ ledgerVersion: 7, transactions: [] });
  });

  it("請求不是 JSON 時回 400", async () => {
    const res = await api("/commit", { method: "POST", headers: { "Content-Type": "application/json" }, body: "{" });
    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
  });
});
