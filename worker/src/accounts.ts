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

/**
 * 大類底下的小類。系統小類（例如「未記錄的現金支出」）由系統使用，不出現在記帳頁。
 * uses 是最近 90 天的交易筆數，記帳頁的圖示格依它排序。
 */
export type GroupedCategory = Category & { isSystem: boolean; uses: number };

export type CategoryGroup = Category & { categories: GroupedCategory[] };

export type PaymentAccount = {
  id: number;
  name: string;
  icon: string | null;
  currency: string;
  /** 現金帳戶只能用現金付款；其他付款帳戶是銀行帳戶，只能刷卡、轉帳或電子支付。 */
  isCash: boolean;
};

/** 記帳頁的預設值：支出用上一筆支出的付款帳戶和付款方式，收入用上一筆收入存入的帳戶。 */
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

/** 帳戶樹：支出和收入的大類 → 小類、付款帳戶，加上記帳頁的預設值和標籤。封存的帳戶不列出。 */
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

/**
 * 沒有封存的付款帳戶；不存在、不是付款帳戶或已封存時回傳 null。
 * includeArchived 時封存的也算：修改舊交易時，原本就記在封存帳戶上的那邊可以留著。
 */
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

/**
 * 全域上次使用的付款帳戶和付款方式：同種類（支出或收入）最後建立的那一筆交易用的。
 * 看建立時間不看交易日，補記舊交易也算上次使用。還沒有這種交易或那個帳戶已封存時，
 * 用排序第一個付款帳戶。付款方式不合帳戶的規則時，改用帳戶允許的第一個。
 */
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
