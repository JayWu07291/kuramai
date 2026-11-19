import { env } from "cloudflare:test";
import { postJson } from "./helpers";

/** 預設主類別、子類別和標籤的 migration：只有 INSERT，重設時重新執行。 */
const DEFAULTS = env.TEST_MIGRATIONS.find((m) => m.name.endsWith("_default_categories.sql"));

/** 送出範例用到的付款帳戶：現金（cash）、玉山（esun）。 */
const ACCOUNTS = [
  { id: "cash", name: "現金", currency: "TWD", is_cash: true, icon: "wallet", sort_order: 1, archived: false },
  { id: "esun", name: "玉山", currency: "TWD", is_cash: false, icon: "landmark", sort_order: 2, archived: false },
];

/**
 * 把帳本設成新帳本加上 2 個付款帳戶，帳本版本號是 version：清空全部資料表，重新寫入預設的主類別、子類別和標籤
 * （支出子類別午餐 lunch、收入子類別薪資 salary 都在其中），再送出付款帳戶。
 */
export async function resetLedger(version: number) {
  await emptyLedger();
  const res = await postJson("/commit", { commitId: crypto.randomUUID(), ledgerVersion: 0, targets: [], rows: { payment_accounts: ACCOUNTS } });
  if (res.status !== 200) throw new Error(`寫入付款帳戶失敗：${res.status} ${await res.text()}`);
  await env.DB.prepare("UPDATE ledger SET version = ?").bind(version).run();
}

/** 把帳本設成剛套用完 migration 的新帳本：只有預設的主類別、子類別和標籤，帳本版本號 0。 */
export async function emptyLedger() {
  if (!DEFAULTS) throw new Error("找不到預設主類別的 migration");
  await env.DB.batch([
    env.DB.prepare("DELETE FROM commits"),
    env.DB.prepare("DELETE FROM monthly_summary"),
    env.DB.prepare("DELETE FROM audit_log"),
    env.DB.prepare("DELETE FROM postings"),
    env.DB.prepare("DELETE FROM transactions"),
    env.DB.prepare("DELETE FROM merchants"),
    env.DB.prepare("DELETE FROM item_preferences"),
    env.DB.prepare("DELETE FROM tags"),
    env.DB.prepare("DELETE FROM subcategories"),
    env.DB.prepare("DELETE FROM categories"),
    env.DB.prepare("DELETE FROM payment_accounts"),
    ...DEFAULTS.queries.map((q) => env.DB.prepare(q)),
    env.DB.prepare("UPDATE ledger SET version = 0"),
  ]);
}
