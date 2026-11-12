import {
  categoriesOf,
  categoriesQuery,
  itemPreferencesOf,
  itemPreferencesQuery,
  merchantsQuery,
  paymentAccountsOf,
  paymentAccountsQuery,
  readWithVersion,
  subcategoriesOf,
  subcategoriesQuery,
  tagsQuery,
} from "./settings";
import { allTransactionsAndPostingsQueries, withPostings } from "./transactions";

/**
 * 全部輸入和全部結果：交易（含軟刪除的交易，deleted_at 有值）和它們的分錄、稽核紀錄、月彙總、付款帳戶、主類別、子類別、
 * 標籤、品項偏好、店家。格式見 `api-examples/export-200.json`。
 * Windows APP 的重算比對、每天的加密備份、完整 JSON 匯出都用它（#138、#124）。
 * 送出編號（commits）只用來處理重送，不是帳本的資料，不在其中。
 * 帳本版本號和全部資料表在同一個 batch 讀：讀到的版本號一定對應這份資料。
 * 分錄和稽核紀錄依 rowid 排序，每列讀 1 次。交易和月彙總要另外排序，每列讀 2 次。子類別還要依主鍵讀主類別，每列讀 3 次。
 * 分錄、稽核紀錄不帶 D1 的列 id：陣列的順序就是寫入的順序。
 */
export async function readExport(db: D1Database) {
  const { ledgerVersion, results } = await readWithVersion(db, [
    ...allTransactionsAndPostingsQueries(db),
    db.prepare("SELECT tx_id, field, old_value, new_value, reason, actor, created_at FROM audit_log ORDER BY id"),
    db.prepare("SELECT month, payment_account_id, subcategory_id, amount FROM monthly_summary ORDER BY month, payment_account_id, subcategory_id"),
    paymentAccountsQuery(db),
    categoriesQuery(db),
    subcategoriesQuery(db),
    tagsQuery(db),
    itemPreferencesQuery(db),
    merchantsQuery(db),
  ]);
  const [txs, postings, audit, summary, accounts, categories, subcategories, tags, itemPreferences, merchants] = results;
  return {
    ledgerVersion,
    transactions: withPostings(txs, postings),
    audit_log: audit.results,
    monthly_summary: summary.results,
    payment_accounts: paymentAccountsOf(accounts.results),
    categories: categoriesOf(categories.results),
    subcategories: subcategoriesOf(subcategories.results),
    tags: tags.results,
    item_preferences: itemPreferencesOf(itemPreferences.results),
    merchants: merchants.results,
  };
}
