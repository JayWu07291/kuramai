import { env } from "cloudflare:test";

/**
 * 把帳本設成空的、版本號是 version，並寫入送出範例用到的付款帳戶和子類別：
 * 現金（cash）、玉山（esun），支出子類別午餐（lunch），收入子類別薪資（salary）。
 * 帳戶和分類的送出由 #160 加入；在那之前，測試直接寫進 D1。
 */
export async function resetLedger(version: number) {
  await env.DB.batch([
    env.DB.prepare("DELETE FROM monthly_summary"),
    env.DB.prepare("DELETE FROM audit_log"),
    env.DB.prepare("DELETE FROM postings"),
    env.DB.prepare("DELETE FROM transactions"),
    env.DB.prepare("DELETE FROM subcategories"),
    env.DB.prepare("DELETE FROM categories"),
    env.DB.prepare("DELETE FROM payment_accounts"),
    env.DB.prepare("UPDATE ledger SET version = ?").bind(version),
    env.DB.prepare("INSERT INTO payment_accounts (id, name, currency) VALUES ('cash', '現金', 'TWD')"),
    env.DB.prepare("INSERT INTO categories (id, name) VALUES ('food', '飲食')"),
    env.DB.prepare("INSERT INTO subcategories (id, category_id, name) VALUES ('lunch', 'food', '午餐')"),
    env.DB.prepare("INSERT INTO payment_accounts (id, name, currency) VALUES ('esun', '玉山', 'TWD')"),
    env.DB.prepare("INSERT INTO categories (id, name) VALUES ('pay', '薪水')"),
    env.DB.prepare("INSERT INTO subcategories (id, category_id, name) VALUES ('salary', 'pay', '薪資')"),
  ]);
}
