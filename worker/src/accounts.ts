import { listTags, type Tag } from "./tags";

export type Category = {
  id: number;
  name: string;
  icon: string | null;
  color: string | null;
};

/** 支出小類。系統小類（例如「未記錄的現金支出」）由系統使用，不出現在記帳頁。 */
export type ExpenseCategory = Category & { isSystem: boolean };

export type ExpenseGroup = Category & { categories: ExpenseCategory[] };

export type PaymentAccount = {
  id: number;
  name: string;
  icon: string | null;
  currency: string;
};

export type Bootstrap = {
  expenseGroups: ExpenseGroup[];
  incomeCategories: Category[];
  paymentAccounts: PaymentAccount[];
  tags: Tag[];
};

type AccountRow = Category & {
  type: "asset" | "income" | "expense" | "equity";
  parent_id: number | null;
  is_group: number;
  is_system: number;
  currency: string;
};

/** 帳戶樹：大類 → 小類、收入小類、付款帳戶，加上標籤。封存的帳戶不列出。 */
export async function loadBootstrap(db: D1Database): Promise<Bootstrap> {
  const tags = await listTags(db);
  const { results } = await db
    .prepare(
      `SELECT id, type, parent_id, is_group, is_system, name, icon, color, currency
       FROM accounts
       WHERE archived_at IS NULL
       ORDER BY sort_order, id`,
    )
    .all<AccountRow>();

  const category = (r: AccountRow): Category => ({ id: r.id, name: r.name, icon: r.icon, color: r.color });

  const expenseGroups = results
    .filter((r) => r.type === "expense" && r.is_group)
    .map((g) => ({
      ...category(g),
      categories: results
        .filter((r) => r.parent_id === g.id)
        .map((r) => ({ ...category(r), isSystem: r.is_system === 1 })),
    }));

  return {
    expenseGroups,
    incomeCategories: results.filter((r) => r.type === "income").map(category),
    paymentAccounts: results
      .filter((r) => r.type === "asset")
      .map((r) => ({ id: r.id, name: r.name, icon: r.icon, currency: r.currency })),
    tags,
  };
}

/** 記帳時預設的付款帳戶：排序第一個、沒有封存的付款帳戶。 */
export async function firstPaymentAccountId(db: D1Database): Promise<number> {
  const row = await db
    .prepare(
      `SELECT id FROM accounts
       WHERE type = 'asset' AND archived_at IS NULL
       ORDER BY sort_order, id LIMIT 1`,
    )
    .first<{ id: number }>();
  if (!row) throw new Error("沒有任何付款帳戶");
  return row.id;
}
