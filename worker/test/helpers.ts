import { SELF } from "cloudflare:test";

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
