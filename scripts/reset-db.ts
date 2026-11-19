// `pnpm api:db:reset:local` 和 `pnpm api:db:reset:test`：把新 Worker 的 D1 重設成種子資料（#168，#148 決定 2）。
// 步驟：① 用規則套件產生種子 SQL（go run ./cmd/seed），加上重建月彙總的 SQL ② 清空 D1 ③ 套用 api/migrations ④ 寫入種子資料。
// 只收本機（local）和測試環境：正式環境的資料是真的，這個 script 不碰它。
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { ENVIRONMENTS, LOCAL_D1_ID, TEST } from "../api/environments.ts";
import { ALL_MONTHS, rebuildMonthsSql } from "../api/src/monthly-summary-sql.ts";
import { API_DIR, cf, run } from "./run.ts";

const ROOT = fileURLToPath(new URL("../", import.meta.url));
/**
 * 產生的種子 SQL 放在 api/.seed（git 不追蹤）。它是 `cf d1 migrations apply` 的另一個 migrations 目錄，記在自己的 d1_seed 表。
 * 種子資料拆成多個檔案：apply 把 1 個檔案當成 1 次查詢，D1 一次查詢最多 100,000 bytes。
 */
const SEED_DIR = ".seed";
/** 本機 D1 的資料：`cf dev` 和本機 D1 的 script 都用 api/.wrangler/state（見 api/package.json）。 */
const LOCAL_D1_STATE = `${API_DIR}.wrangler/state/v3/d1`;

/** `cf d1 query` 的 body 檔放在暫存目錄，不放進 .seed：.seed 是 migrations 目錄。 */
const QUERY_DIR = mkdtempSync(join(tmpdir(), "kuramai-reset-"));

/**
 * 對雲端 D1 執行 SQL，回傳最後一個語句的結果列。SQL 寫成 JSON 檔再用 `--body @檔案` 傳：Windows 上經過 npx 的行內 JSON 會壞掉。
 * 輸出是 `[{ results, success, meta }]`（每個語句 1 個，2026-11-12 對 kuramai-test 查過）。讀不懂就停，不當成沒有資料。
 */
function query(d1Id: string, sql: string): Record<string, unknown>[] {
  const body = join(QUERY_DIR, "query.json");
  writeFileSync(body, JSON.stringify({ sql }));
  // `cf` 遇到 API 錯誤時 exit code 也可能是 0，所以看輸出判斷。
  const out = cf(TEST, ["d1", "query", d1Id, "--body", `@${body}`], true);
  let parsed: unknown;
  try {
    parsed = JSON.parse(out);
  } catch {
    parsed = undefined;
  }
  const last = Array.isArray(parsed) ? (parsed.at(-1) as { results?: unknown; success?: unknown } | undefined) : undefined;
  if (!last || last.success !== true || !Array.isArray(last.results)) {
    console.error(`✗ 讀不懂 cf d1 query 的輸出：\n${out}`);
    process.exit(1);
  }
  return last.results as Record<string, unknown>[];
}

const LIST_TABLES =
  "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT GLOB 'sqlite_*' AND name NOT GLOB '_cf_*' ORDER BY rowid";

/**
 * 刪掉雲端 D1 的全部資料表，包含記錄 migration 的 d1_migrations 和 d1_seed：之後重新套用全部 migration。
 * `_cf_` 開頭是 D1 自己的資料表，不能刪。外鍵延到最後才檢查：全部刪完時不會有違反外鍵的列。
 * 刪完再列一次，還有資料表就停：不在沒清空的 D1 上套用 migration。
 */
function dropAllTables(d1Id: string) {
  const tables = query(d1Id, LIST_TABLES).map((r) => String(r.name));
  console.log(tables.length === 0 ? "（沒有資料表）" : tables.join("、"));
  if (tables.length === 0) return;
  // 後建立的資料表大多參照先建立的，所以倒過來刪。
  const drops = tables.reverse().map((t) => `DROP TABLE "${t.replaceAll('"', '""')}"`);
  query(d1Id, ["PRAGMA defer_foreign_keys = on", ...drops].join("; "));
  const left = query(d1Id, LIST_TABLES).map((r) => String(r.name));
  if (left.length > 0) {
    console.error(`✗ 清空後還有資料表：${left.join("、")}`);
    process.exit(1);
  }
}

const target = process.argv[2] ?? "";
if (target !== "local" && target !== TEST) {
  console.error(`用法：node scripts/reset-db.ts <local|${TEST}>。正式環境不能重設。`);
  process.exit(1);
}

console.log("▶ ① 產生種子 SQL");
rmSync(`${API_DIR}${SEED_DIR}`, { recursive: true, force: true });
mkdirSync(`${API_DIR}${SEED_DIR}`);
run("go", ["run", "./cmd/seed", "-dir", `api/${SEED_DIR}`], { cwd: ROOT });
// 種子 SQL 沒有月彙總：載入後用 Worker 送出時的同一個語句重建全部月份（ADR-0010）。檔名排在種子檔案（0001_seed.sql……）之後。
writeFileSync(
  `${API_DIR}${SEED_DIR}/9999_monthly_summary.sql`,
  `-- 重建全部月份的月彙總：scripts/reset-db.ts 用 api/src/monthly-summary-sql.ts 產生，不要手改。\n${rebuildMonthsSql(ALL_MONTHS).join(";\n")};\n`,
);

if (target === "local") {
  console.log("\n▶ ② 清空本機 D1");
  try {
    rmSync(LOCAL_D1_STATE, { recursive: true, force: true });
  } catch (err) {
    // `cf dev` 開著時 Windows 鎖住資料庫檔案。
    console.error(`✗ 刪不掉 ${LOCAL_D1_STATE}：先停掉 pnpm api:dev 再重設。\n${String(err)}`);
    process.exit(1);
  }
  const local = (dir: string, table: string[] = []) =>
    cf("development", ["d1", "migrations", "apply", LOCAL_D1_ID, "--local", "--dir", dir, ...table, "--persist-to", ".wrangler/state"]);
  console.log("\n▶ ③ 套用 migration");
  local("migrations");
  console.log("\n▶ ④ 寫入種子資料");
  local(SEED_DIR, ["--table", "d1_seed"]);
} else {
  const { d1Id, url } = ENVIRONMENTS[TEST];
  console.log(`\n▶ ② 清空 ${TEST} 的 D1`);
  dropAllTables(d1Id);
  console.log("\n▶ ③ 套用 migration");
  cf(TEST, ["d1", "migrations", "apply", d1Id, "--dir", "migrations"]);
  console.log("\n▶ ④ 寫入種子資料");
  cf(TEST, ["d1", "migrations", "apply", d1Id, "--dir", SEED_DIR, "--table", "d1_seed"]);
  console.log(`\n✓ ${url} 的 D1 已重設成種子資料`);
}
