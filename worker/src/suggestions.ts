import { defaultPayment } from "./accounts";
import { ApiError } from "./errors";
import { fitMethod, type PaymentMethod } from "./payment";
import type { CategoryKind } from "./transaction-kinds";

/** 品項帶入的付款帳戶和付款方式；收入沒有付款方式。 */
export type SuggestedPayment = { accountId: number; method: PaymentMethod | null };

export type ItemSuggestion = {
  item: string;
  /** 上次用這個品項記的金額（正的台幣元）。 */
  lastAmount: number;
  /** 這個品項上次用的值；那個付款帳戶已封存時，改用全域上次用的值。 */
  payment: SuggestedPayment;
  hidden: boolean;
};

export type Suggestions = {
  /** 常用品項列：最近 90 天用過、沒有隱藏的品項，最多 5 個。 */
  quick: ItemSuggestion[];
  /** 「更多」清單：這個小類用過的所有品項，包括超過 90 天沒用和隱藏的。 */
  items: ItemSuggestion[];
  /** 全域上次使用的付款帳戶和付款方式。 */
  lastPayment: SuggestedPayment;
};

const QUICK_LIMIT = 5;
const RECENT_DAYS = 90;

/** 台灣時間的今天往前推 days - 1 天，含今天共 days 天。 */
function windowStart(days: number, now = Date.now()): string {
  const taipei = now + 8 * 3600_000;
  return new Date(taipei - (days - 1) * 86400_000).toISOString().slice(0, 10);
}

type CategoryRow = { id: number; name: string; type: CategoryKind };

async function findCategory(db: D1Database, id: number): Promise<CategoryRow> {
  const row = await db
    .prepare(
      `SELECT id, name, type FROM accounts
       WHERE id = ? AND type IN ('expense', 'income') AND is_group = 0 AND archived_at IS NULL`,
    )
    .bind(id)
    .first<CategoryRow>();
  if (!row) throw new ApiError(400, "INVALID_CATEGORY", "必須選擇一個小類");
  return row;
}

type ItemRow = {
  item: string;
  last_amount: number;
  account_id: number;
  account_archived: number;
  is_cash: number;
  payment_method: PaymentMethod | null;
  /** 最近 90 天的使用次數。 */
  recent: number;
  hidden: number;
};

/**
 * 某個小類的常用品項。排序依最近 90 天（依交易日）的使用次數，次數相同時最近用過的排前面。
 * 「上次」和全域上次使用一樣看建立時間不看交易日，補記舊交易也算上次使用。
 * 品項是小類名的交易（沒填品項）不列出，因為記帳頁的第一張永遠是小類名。
 */
export async function loadSuggestions(db: D1Database, categoryId: number): Promise<Suggestions> {
  const category = await findCategory(db, categoryId);
  const [global, { results }] = await Promise.all([
    defaultPayment(db, category.type),
    db
      .prepare(
        `WITH used AS (
           SELECT t.item, t.date, t.created_at, t.rowid AS rid, t.payment_method,
                  ABS(c.amount) AS amount, a.id AS account_id,
                  a.archived_at IS NOT NULL AS account_archived, a.is_cash
           FROM transactions t
           JOIN postings c ON c.tx_id = t.id AND c.account_id = ?1
           JOIN postings p ON p.tx_id = t.id
           JOIN accounts a ON a.id = p.account_id AND a.type = 'asset'
           WHERE t.deleted_at IS NULL AND t.item <> ?2
         ),
         ranked AS (
           SELECT *,
                  ROW_NUMBER() OVER (PARTITION BY item ORDER BY created_at DESC, rid DESC) AS nth,
                  SUM(date >= ?3) OVER (PARTITION BY item) AS recent
           FROM used
         )
         SELECT r.item, r.amount AS last_amount, r.account_id, r.account_archived, r.is_cash, r.payment_method,
                r.recent, COALESCE(ip.hidden, 0) AS hidden
         FROM ranked r
         LEFT JOIN item_preferences ip ON ip.category_id = ?1 AND ip.item = r.item
         WHERE r.nth = 1
         ORDER BY r.recent DESC, r.created_at DESC, r.rid DESC`,
      )
      .bind(category.id, category.name, windowStart(RECENT_DAYS))
      .all<ItemRow>(),
  ]);

  // 收入沒有付款方式。
  const payment = (accountId: number, method: PaymentMethod): SuggestedPayment => ({
    accountId,
    method: category.type === "income" ? null : method,
  });
  const lastPayment = payment(global.account.id, global.method);
  const toSuggestion = (r: ItemRow): ItemSuggestion => ({
    item: r.item,
    lastAmount: r.last_amount,
    payment: r.account_archived ? lastPayment : payment(r.account_id, fitMethod(r.is_cash === 1, r.payment_method)),
    hidden: r.hidden === 1,
  });

  return {
    quick: results
      .filter((r) => r.recent > 0 && r.hidden === 0)
      .slice(0, QUICK_LIMIT)
      .map(toSuggestion),
    items: results.map(toSuggestion),
    lastPayment,
  };
}

export type ItemPreference = { categoryId: number; item: string; hidden: boolean };

/** 隱藏或取消隱藏某個小類底下的品項。還沒用過的品項也可以先設定。 */
export async function saveItemPreference(db: D1Database, pref: ItemPreference): Promise<ItemPreference> {
  await findCategory(db, pref.categoryId);
  await db
    .prepare(
      `INSERT INTO item_preferences (category_id, item, hidden, updated_at) VALUES (?1, ?2, ?3, ?4)
       ON CONFLICT (category_id, item) DO UPDATE SET hidden = ?3, updated_at = ?4`,
    )
    .bind(pref.categoryId, pref.item, pref.hidden ? 1 : 0, new Date().toISOString())
    .run();
  return pref;
}
