import { env } from "cloudflare:test";
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { type FxSource, setFxSource } from "../src/fx";
import type { TransactionFields } from "../src/transactions";
import { api, bootstrap, expense, newAccount, postJson, transfer } from "./helpers";

// 交易的每個可修改欄位都要走完整條路：寫入、讀回、稽核快照、修改時沿用。
// 漏掉一處時，對應的測試會失敗；新增欄位時，`covered` 的型別檢查會要求先把它加進情境。

let restore: FxSource;
beforeAll(() => {
  restore = setFxSource(async () => 0.2);
});
afterAll(() => setFxSource(restore));

const send = (method: string, id: string, body: unknown) =>
  api(`/transactions/${id}`, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

async function auditOf(txId: string) {
  const { results } = await env.DB.prepare("SELECT field, reason FROM audit_log WHERE tx_id = ? ORDER BY id")
    .bind(txId)
    .all<{ field: string; reason: string }>();
  return results;
}

/** 每個欄位都不是預設值的兩筆交易：電子支付付外幣的支出，和台幣換日圓的兌換。 */
async function scenarios() {
  const accounts = await bootstrap();
  const tag = (await (await postJson("/tags", { name: `欄位 ${crypto.randomUUID().slice(0, 8)}` })).json()) as any;
  const twdBank = (await newAccount()).id;
  const jpyBank = (await newAccount({ isCash: false, currency: "JPY" })).id;
  const common = { date: "2021-03-04", note: "和朋友", tagIds: [tag.id] };
  const epay = {
    kind: "expense" as const,
    ...common,
    item: "拉麵",
    categoryId: accounts.category("午餐").id,
    paymentAccountId: twdBank,
    paymentMethod: "epay" as const,
    currency: "JPY" as const,
    amount: 1000,
    homeAmount: 220,
  };
  const exchange = { kind: "transfer" as const, ...common, item: "換日圓", fromAccountId: twdBank, toAccountId: jpyBank, amount: 3000, toAmount: 13000 };
  // 新增欄位時這裡會型別錯誤：先在情境裡給它一個不是預設值的值。
  const covered: Record<keyof TransactionFields, unknown> = { ...epay, ...exchange };
  void covered;
  return { epay: expense(epay), exchange: transfer(exchange) };
}

/** 稽核紀錄裡應該出現的欄位：送出的每個欄位，扣掉 id 和 source。 */
const fieldsOf = (body: Record<string, unknown>) => Object.keys(body).filter((k) => k !== "id" && k !== "source").sort();

describe("交易欄位的完整路徑", () => {
  it.each(["epay", "exchange"] as const)("%s：新增時每個欄位都寫進稽核快照", async (name) => {
    const body = (await scenarios())[name];

    expect((await postJson("/transactions", body)).status).toBe(201);

    const created = (await auditOf(body.id)).filter((r) => r.reason === "新增").map((r) => r.field);
    expect(created.sort()).toEqual(fieldsOf(body));
  });

  it.each(["epay", "exchange"] as const)("%s：只改品項時，其他欄位讀回後原樣沿用", async (name) => {
    const body = (await scenarios())[name];
    expect((await postJson("/transactions", body)).status).toBe(201);

    const res = await send("PATCH", body.id, { version: 1, item: "改過的品項", source: "web" });

    expect(res.status).toBe(200);
    // 讀取（toTransaction）或修改（patchedFields）漏掉一個欄位時，它會被當成改掉了，多出一筆稽核紀錄。
    expect((await auditOf(body.id)).filter((r) => r.reason === "修改").map((r) => r.field)).toEqual(["item"]);
  });
});
