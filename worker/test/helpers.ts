import { env, SELF } from "cloudflare:test";
import { expect } from "vitest";

export const api = (path: string, init?: RequestInit) =>
  SELF.fetch(`https://ledger.test/api${path}`, init);

export const postJson = (path: string, body: unknown) =>
  api(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });

type Named = { id: number; name: string };

export async function bootstrap(): Promise<{
  category: (name: string) => Named;
  group: (name: string) => Named;
  incomeCategory: (name: string) => Named;
  incomeGroup: (name: string) => Named;
  paymentAccount: (name: string) => Named;
}> {
  const body: any = await (await api("/bootstrap")).json();
  const categories: Named[] = body.expenseGroups.flatMap((g: any) => g.categories);
  const find = (list: Named[], name: string) => {
    const found = list.find((x) => x.name === name);
    if (!found) throw new Error(`找不到 ${name}`);
    return found;
  };
  return {
    category: (name) => find(categories, name),
    group: (name) => find(body.expenseGroups, name),
    incomeCategory: (name) => find(body.incomeGroups.flatMap((g: any) => g.categories), name),
    incomeGroup: (name) => find(body.incomeGroups, name),
    paymentAccount: (name) => find(body.paymentAccounts, name),
  };
}

export function expense(overrides: Record<string, unknown> = {}) {
  return {
    id: crypto.randomUUID(),
    kind: "expense",
    date: "2026-10-20",
    item: "好吃便當",
    amount: 120,
    source: "web",
    ...overrides,
  };
}

export function income(overrides: Record<string, unknown> = {}) {
  return expense({ kind: "income", item: "十月薪水", amount: 30000, ...overrides });
}

export function transfer(overrides: Record<string, unknown> = {}) {
  return {
    id: crypto.randomUUID(),
    kind: "transfer",
    date: "2026-10-20",
    item: "",
    amount: 3000,
    source: "web",
    ...overrides,
  };
}

/** API 錯誤回應的 code（`{ error: { code, message } }`）。 */
export const errorCode = async (res: Response) => ((await res.json()) as any).error.code;

/** 某個月（YYYY-MM）的月支出、月收入和結餘。 */
export const summaryOf = async (month: string) => (await api(`/summary?month=${month}`)).json() as Promise<any>;

/** 新增一個名稱不重複的付款帳戶。每個測試用自己的帳戶，餘額才不會被其他測試記的交易影響。 */
export async function newAccount(overrides: Record<string, unknown> = {}): Promise<any> {
  const res = await postJson("/accounts", { name: `測試帳戶 ${crypto.randomUUID().slice(0, 8)}`, ...overrides });
  expect(res.status).toBe(201);
  return res.json();
}

/** 帳戶頁上這個付款帳戶的那一列，含餘額和期初餘額。 */
export async function balanceOf(id: number): Promise<any> {
  const body: any = await (await api("/accounts/balances")).json();
  const found = body.accounts.find((a: any) => a.id === id);
  if (!found) throw new Error(`餘額裡沒有帳戶 ${id}`);
  return found;
}

/** 一筆交易存在 D1 的分錄，金額由大到小。 */
export async function postingsOf(txId: string) {
  const { results } = await env.DB.prepare(
    "SELECT account_id, amount FROM postings WHERE tx_id = ? ORDER BY amount DESC",
  )
    .bind(txId)
    .all<{ account_id: number; amount: number }>();
  return results;
}
