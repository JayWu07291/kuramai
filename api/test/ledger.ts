import { env } from "cloudflare:test";
import { postJson } from "./helpers";

const DEFAULTS = env.TEST_MIGRATIONS.find((m) => m.name.endsWith("_default_categories.sql"));

const ACCOUNTS = [
  { id: "cash", name: "現金", currency: "TWD", is_cash: true, icon: "wallet", sort_order: 1, archived: false },
  { id: "esun", name: "玉山", currency: "TWD", is_cash: false, icon: "landmark", sort_order: 2, archived: false },
];

export async function resetLedger(version: number) {
  await emptyLedger();
  const res = await postJson("/commit", { commitId: crypto.randomUUID(), ledgerVersion: 0, targets: [], rows: { payment_accounts: ACCOUNTS } });
  if (res.status !== 200) throw new Error(`寫入付款帳戶失敗：${res.status} ${await res.text()}`);
  await env.DB.prepare("UPDATE ledger SET version = ?").bind(version).run();
}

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
