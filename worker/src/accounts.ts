import { categoryUses } from "./categories";
import type { AccountSummary } from "./entry-rules";
import { fitMethod, type PaymentMethod } from "./payment";
import { listTags, type Tag } from "./tags";
import type { CategoryKind } from "./transaction-kinds";

export type Category = {
  id: number;
  name: string;
  icon: string | null;
  color: string | null;
};

export type GroupedCategory = Category & { isSystem: boolean; uses: number };

export type CategoryGroup = Category & { categories: GroupedCategory[] };

export type PaymentAccount = {
  id: number;
  name: string;
  icon: string | null;
  currency: string;
  isCash: boolean;
};

export type PaymentDefaults = {
  expense: { accountId: number; method: PaymentMethod };
  income: { accountId: number };
};

export type Bootstrap = {
  expenseGroups: CategoryGroup[];
  incomeGroups: CategoryGroup[];
  paymentAccounts: PaymentAccount[];
  paymentDefaults: PaymentDefaults;
  tags: Tag[];
};

type AccountRow = Category & {
  type: "asset" | "income" | "expense" | "equity";
  parent_id: number | null;
  is_group: number;
  is_system: number;
  is_cash: number;
  currency: string;
};

export async function loadBootstrap(db: D1Database): Promise<Bootstrap> {
  const [tags, uses, expenseDefault, incomeDefault] = await Promise.all([
    listTags(db),
    categoryUses(db),
    defaultPayment(db, "expense"),
    defaultPayment(db, "income"),
  ]);
  const { results } = await db
    .prepare(
      `SELECT id, type, parent_id, is_group, is_system, is_cash, name, icon, color, currency
       FROM accounts
       WHERE archived_at IS NULL
       ORDER BY sort_order, id`,
    )
    .all<AccountRow>();

  const category = (r: AccountRow): Category => ({ id: r.id, name: r.name, icon: r.icon, color: r.color });

  const groups = (type: "expense" | "income"): CategoryGroup[] =>
    results
      .filter((r) => r.type === type && r.is_group)
      .map((g) => ({
        ...category(g),
        categories: results
          .filter((r) => r.parent_id === g.id)
          .map((r) => ({ ...category(r), isSystem: r.is_system === 1, uses: uses.get(r.id) ?? 0 })),
      }));

  return {
    expenseGroups: groups("expense"),
    incomeGroups: groups("income"),
    paymentAccounts: results
      .filter((r) => r.type === "asset")
      .map((r) => ({ id: r.id, name: r.name, icon: r.icon, currency: r.currency, isCash: r.is_cash === 1 })),
    paymentDefaults: {
      expense: { accountId: expenseDefault.account.id, method: expenseDefault.method },
      income: { accountId: incomeDefault.account.id },
    },
    tags,
  };
}

export async function findPaymentAccount(
  db: D1Database,
  id: number,
  includeArchived = false,
): Promise<AccountSummary | null> {
  const row = await db
    .prepare("SELECT id, name, is_cash, currency FROM accounts WHERE id = ? AND type = 'asset' AND (archived_at IS NULL OR ?)")
    .bind(id, includeArchived ? 1 : 0)
    .first<{ id: number; name: string; is_cash: number; currency: string }>();
  return row && { id: row.id, name: row.name, isCash: row.is_cash === 1, currency: row.currency };
}

export async function defaultPayment(
  db: D1Database,
  kind: CategoryKind,
): Promise<{ account: AccountSummary; method: PaymentMethod }> {
  const last = await db
    .prepare(
      `SELECT a.id, a.is_cash, t.payment_method
       FROM transactions t
       JOIN postings p ON p.tx_id = t.id
       JOIN accounts a ON a.id = p.account_id AND a.type = 'asset'
       WHERE t.kind = ? AND t.deleted_at IS NULL
       ORDER BY t.created_at DESC, t.rowid DESC LIMIT 1`,
    )
    .bind(kind)
    .first<{ id: number; is_cash: number; payment_method: PaymentMethod | null }>();
  const account =
    (last && (await findPaymentAccount(db, last.id))) ??
    (await db
      .prepare(
        `SELECT id, name, is_cash, currency FROM accounts
         WHERE type = 'asset' AND archived_at IS NULL
         ORDER BY sort_order, id LIMIT 1`,
      )
      .first<{ id: number; name: string; is_cash: number; currency: string }>()
      .then((row) => row && { id: row.id, name: row.name, isCash: row.is_cash === 1, currency: row.currency }));
  if (!account) throw new Error("沒有任何付款帳戶");
  const method = account.id === last?.id ? last.payment_method : null;
  return { account, method: fitMethod(account.isCash, method) };
}
