import { ledgerVersionOf, ledgerVersionQuery } from "./transactions";

// 付款帳戶、主類別、子類別、標籤、品項偏好：沒有自己的版本，送出時依 id upsert，後送出的覆蓋前面的（#149）。
// 欄位的值合不合規則（名稱重複、幣別或種類改變、封存系統子類別）由 Go 規則套件決定，Worker 只照寫。

export type PaymentAccountRow = {
  id: string;
  name: string;
  currency: string;
  is_cash: boolean;
  icon: string | null;
  sort_order: number;
  archived: boolean;
};

export type CategoryRow = {
  id: string;
  kind: string;
  name: string;
  icon: string | null;
  color: string | null;
  sort_order: number;
  archived: boolean;
};

export type SubcategoryRow = {
  id: string;
  category_id: string;
  name: string;
  icon: string | null;
  color: string | null;
  sort_order: number;
  is_system: boolean;
  archived: boolean;
};

export type TagRow = { id: string; name: string; sort_order: number };

/** 品項偏好依（子類別, 品項）upsert。 */
export type ItemPreferenceRow = { subcategory_id: string; item: string; hidden: boolean; updated_at: string };

/** 店家依 id upsert。last_ 開頭的欄位是自動帶入的偏好，由 Go 規則套件算出。 */
export type MerchantRow = {
  id: string;
  name: string;
  last_subcategory_id: string | null;
  last_payment_account_id: string | null;
  last_item: string | null;
};

export type SettingsRows = {
  payment_accounts: PaymentAccountRow[];
  categories: CategoryRow[];
  subcategories: SubcategoryRow[];
  tags: TagRow[];
  item_preferences: ItemPreferenceRow[];
  merchants: MerchantRow[];
};

/** D1 沒有布林，存成 0／1。 */
const bit = (b: boolean) => (b ? 1 : 0);

/**
 * upsert 的語句。順序依外鍵：主類別在子類別前、子類別在品項偏好和店家前；writeCommit 把它們放在交易和分錄前，
 * 同一次送出新增的付款帳戶和子類別，分錄就可以用。
 */
export function upsertSettings(db: D1Database, rows: SettingsRows): D1PreparedStatement[] {
  return [
    ...rows.payment_accounts.map((a) =>
      db
        .prepare(
          `INSERT INTO payment_accounts (id, name, currency, is_cash, icon, sort_order, archived) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)
           ON CONFLICT (id) DO UPDATE SET name = excluded.name, currency = excluded.currency, is_cash = excluded.is_cash,
             icon = excluded.icon, sort_order = excluded.sort_order, archived = excluded.archived`,
        )
        .bind(a.id, a.name, a.currency, bit(a.is_cash), a.icon, a.sort_order, bit(a.archived)),
    ),
    ...rows.categories.map((c) =>
      db
        .prepare(
          `INSERT INTO categories (id, kind, name, icon, color, sort_order, archived) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)
           ON CONFLICT (id) DO UPDATE SET kind = excluded.kind, name = excluded.name, icon = excluded.icon,
             color = excluded.color, sort_order = excluded.sort_order, archived = excluded.archived`,
        )
        .bind(c.id, c.kind, c.name, c.icon, c.color, c.sort_order, bit(c.archived)),
    ),
    ...rows.subcategories.map((s) =>
      db
        .prepare(
          `INSERT INTO subcategories (id, category_id, name, icon, color, sort_order, is_system, archived)
           VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8)
           ON CONFLICT (id) DO UPDATE SET category_id = excluded.category_id, name = excluded.name, icon = excluded.icon,
             color = excluded.color, sort_order = excluded.sort_order, is_system = excluded.is_system, archived = excluded.archived`,
        )
        .bind(s.id, s.category_id, s.name, s.icon, s.color, s.sort_order, bit(s.is_system), bit(s.archived)),
    ),
    ...rows.tags.map((t) =>
      db
        .prepare(
          `INSERT INTO tags (id, name, sort_order) VALUES (?1, ?2, ?3)
           ON CONFLICT (id) DO UPDATE SET name = excluded.name, sort_order = excluded.sort_order`,
        )
        .bind(t.id, t.name, t.sort_order),
    ),
    ...rows.item_preferences.map((p) =>
      db
        .prepare(
          `INSERT INTO item_preferences (subcategory_id, item, hidden, updated_at) VALUES (?1, ?2, ?3, ?4)
           ON CONFLICT (subcategory_id, item) DO UPDATE SET hidden = excluded.hidden, updated_at = excluded.updated_at`,
        )
        .bind(p.subcategory_id, p.item, bit(p.hidden), p.updated_at),
    ),
    ...rows.merchants.map((m) =>
      db
        .prepare(
          `INSERT INTO merchants (id, name, last_subcategory_id, last_payment_account_id, last_item) VALUES (?1, ?2, ?3, ?4, ?5)
           ON CONFLICT (id) DO UPDATE SET name = excluded.name, last_subcategory_id = excluded.last_subcategory_id,
             last_payment_account_id = excluded.last_payment_account_id, last_item = excluded.last_item`,
        )
        .bind(m.id, m.name, m.last_subcategory_id, m.last_payment_account_id, m.last_item),
    ),
  ];
}

/** 把讀到的列中 0／1 的欄位轉回布林。 */
const withBooleans = (rows: Record<string, unknown>[], fields: string[]) =>
  rows.map((r) => ({ ...r, ...Object.fromEntries(fields.map((f) => [f, r[f] === 1])) }));

// 讀取的語句和把結果轉成回應的函式。列表端點和 export 共用，回應中同一種列的格式相同。

/** 全部付款帳戶（包含封存的），依順序。 */
export const paymentAccountsQuery = (db: D1Database) =>
  db.prepare("SELECT id, name, currency, is_cash, icon, sort_order, archived FROM payment_accounts ORDER BY sort_order, id");
export const paymentAccountsOf = (rows: Record<string, unknown>[]) => withBooleans(rows, ["is_cash", "archived"]);

/** 全部主類別（包含封存的）：支出在前、收入在後，各自依順序。 */
export const categoriesQuery = (db: D1Database) =>
  db.prepare("SELECT id, kind, name, icon, color, sort_order, archived FROM categories ORDER BY kind, sort_order, id");
export const categoriesOf = (rows: Record<string, unknown>[]) => withBooleans(rows, ["archived"]);

/** 全部子類別（包含封存的和系統子類別）：依主類別的順序，再依自己的順序。 */
export const subcategoriesQuery = (db: D1Database) =>
  db.prepare(
    `SELECT s.id, s.category_id, s.name, s.icon, s.color, s.sort_order, s.is_system, s.archived
     FROM subcategories s JOIN categories c ON c.id = s.category_id
     ORDER BY c.kind, c.sort_order, c.id, s.sort_order, s.id`,
  );
export const subcategoriesOf = (rows: Record<string, unknown>[]) => withBooleans(rows, ["is_system", "archived"]);

/** 全部標籤，依順序。 */
export const tagsQuery = (db: D1Database) => db.prepare("SELECT id, name, sort_order FROM tags ORDER BY sort_order, id");

/** 全部品項偏好，依子類別、品項。 */
export const itemPreferencesQuery = (db: D1Database) =>
  db.prepare("SELECT subcategory_id, item, hidden, updated_at FROM item_preferences ORDER BY subcategory_id, item");
export const itemPreferencesOf = (rows: Record<string, unknown>[]) => withBooleans(rows, ["hidden"]);

/** 全部店家和自動帶入的偏好，依名稱。 */
export const merchantsQuery = (db: D1Database) =>
  db.prepare("SELECT id, name, last_subcategory_id, last_payment_account_id, last_item FROM merchants ORDER BY name, id");

/** 帳本版本號和 queries 在同一個 batch 讀：讀到的版本號一定對應這些清單。 */
export async function readWithVersion(db: D1Database, queries: D1PreparedStatement[]) {
  const [ledger, ...results] = await db.batch<Record<string, unknown>>([ledgerVersionQuery(db), ...queries]);
  return { ledgerVersion: ledgerVersionOf(ledger), results };
}

/** 全部付款帳戶（包含封存的），依順序。格式見 `api-examples/payment-accounts-200.json`。 */
export async function listPaymentAccounts(db: D1Database) {
  const { ledgerVersion, results } = await readWithVersion(db, [paymentAccountsQuery(db)]);
  return { ledgerVersion, payment_accounts: paymentAccountsOf(results[0].results) };
}

/** 全部主類別和子類別（包含封存的和系統子類別）。格式見 `api-examples/categories-200.json`。 */
export async function listCategories(db: D1Database) {
  const { ledgerVersion, results } = await readWithVersion(db, [categoriesQuery(db), subcategoriesQuery(db)]);
  return { ledgerVersion, categories: categoriesOf(results[0].results), subcategories: subcategoriesOf(results[1].results) };
}

/** 全部標籤，依順序。格式見 `api-examples/tags-200.json`。 */
export async function listTags(db: D1Database) {
  const { ledgerVersion, results } = await readWithVersion(db, [tagsQuery(db)]);
  return { ledgerVersion, tags: results[0].results };
}

/** 全部店家和自動帶入的偏好，依名稱。格式見 `api-examples/merchants-200.json`。 */
export async function listMerchants(db: D1Database) {
  const { ledgerVersion, results } = await readWithVersion(db, [merchantsQuery(db)]);
  return { ledgerVersion, merchants: results[0].results };
}

/**
 * 每個付款帳戶（包含封存的）的餘額：沒有刪除的交易記在這個帳戶上的分錄的台幣金額加總，沒有分錄時是 0。依付款帳戶的順序。
 * 外幣帳戶的原幣餘額和換匯成本由 #162 加入。格式見 `api-examples/balances-200.json`。
 */
export async function listBalances(db: D1Database) {
  const { ledgerVersion, results } = await readWithVersion(db, [
    db.prepare(
      `SELECT a.id AS payment_account_id, COALESCE(SUM(t.amount), 0) AS amount
       FROM payment_accounts a
       LEFT JOIN (
         SELECT p.payment_account_id, p.amount FROM postings p JOIN transactions tx ON tx.id = p.tx_id WHERE tx.deleted_at IS NULL
       ) t ON t.payment_account_id = a.id
       GROUP BY a.id
       ORDER BY a.sort_order, a.id`,
    ),
  ]);
  return { ledgerVersion, balances: results[0].results };
}
