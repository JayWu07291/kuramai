import { CATEGORIES, fromDb, MERCHANTS, PAYMENT_ACCOUNTS, selectAll, SUBCATEGORIES, TAGS } from "./tables";
import { ledgerVersionOf, ledgerVersionQuery } from "./transactions";

// 付款帳戶、主類別、子類別、標籤、品項偏好、店家：沒有自己的版本，送出時依 key upsert，後送出的覆蓋前面的（#149）。
// 欄位的值合不合規則（名稱重複、幣別或種類改變、封存系統子類別）由 Go 規則套件決定，Worker 只照寫。
// 欄位、排序和 0／1 的轉換寫在 tables.ts 的描述；列表端點和 export 共用它們，回應中同一種列的格式相同。

/** 帳本版本號和 queries 在同一個 batch 讀：讀到的版本號一定對應這些清單。 */
export async function readWithVersion(db: D1Database, queries: D1PreparedStatement[]) {
  const [ledger, ...results] = await db.batch<Record<string, unknown>>([ledgerVersionQuery(db), ...queries]);
  return { ledgerVersion: ledgerVersionOf(ledger), results };
}

/** 全部付款帳戶（包含封存的），依順序。格式見 `api-examples/payment-accounts-200.json`。 */
export async function listPaymentAccounts(db: D1Database) {
  const { ledgerVersion, results } = await readWithVersion(db, [selectAll(db, PAYMENT_ACCOUNTS)]);
  return { ledgerVersion, payment_accounts: fromDb(PAYMENT_ACCOUNTS, results[0].results) };
}

/** 全部主類別和子類別（包含封存的和系統子類別）。格式見 `api-examples/categories-200.json`。 */
export async function listCategories(db: D1Database) {
  const { ledgerVersion, results } = await readWithVersion(db, [selectAll(db, CATEGORIES), selectAll(db, SUBCATEGORIES)]);
  return { ledgerVersion, categories: fromDb(CATEGORIES, results[0].results), subcategories: fromDb(SUBCATEGORIES, results[1].results) };
}

/** 全部標籤，依順序。格式見 `api-examples/tags-200.json`。 */
export async function listTags(db: D1Database) {
  const { ledgerVersion, results } = await readWithVersion(db, [selectAll(db, TAGS)]);
  return { ledgerVersion, tags: fromDb(TAGS, results[0].results) };
}

/** 全部店家和自動帶入的偏好，依名稱。格式見 `api-examples/merchants-200.json`。 */
export async function listMerchants(db: D1Database) {
  const { ledgerVersion, results } = await readWithVersion(db, [selectAll(db, MERCHANTS)]);
  return { ledgerVersion, merchants: fromDb(MERCHANTS, results[0].results) };
}

type BalanceRow = { payment_account_id: string; currency: string; amount: number; orig_amount: number };

/**
 * 每個付款帳戶（包含封存的）的餘額，依付款帳戶的順序。格式見 `api-examples/balances-200.json`。
 * 餘額是這個帳戶全部月份的月彙總加總（ADR-0010），等於沒有刪除的交易記在這個帳戶上的分錄的台幣金額加總。
 * 沒有格的帳戶是 0。外幣帳戶多 1 個 orig_amount：原幣餘額（百分之一單位）。換匯成本由 #162 加入。
 */
export async function listBalances(db: D1Database) {
  const { ledgerVersion, results } = await readWithVersion(db, [
    db.prepare(
      `SELECT a.id AS payment_account_id, a.currency, COALESCE(SUM(s.amount), 0) AS amount, COALESCE(SUM(s.orig_amount), 0) AS orig_amount
       FROM payment_accounts a
       LEFT JOIN monthly_summary s ON s.payment_account_id = a.id
       GROUP BY a.id
       ORDER BY a.sort_order, a.id`,
    ),
  ]);
  const balances = (results[0].results as BalanceRow[]).map(({ payment_account_id, currency, amount, orig_amount }) =>
    currency === "TWD" ? { payment_account_id, amount } : { payment_account_id, amount, orig_amount },
  );
  return { ledgerVersion, balances };
}
