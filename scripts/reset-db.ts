// `pnpm api:db:reset:local` 和 `pnpm api:db:reset:test`：把新 Worker 的 D1 重設成種子資料（#168，#148 決定 2）。
// 步驟：① 用規則套件產生種子 SQL（go run ./cmd/seed）② 清空 D1 ③ 套用 api/migrations ④ 寫入種子資料。
// 只收本機（local）和測試環境：正式環境的資料是真的，這個 script 不碰它。
import { spawnSync } from "node:child_process";
import { mkdirSync, rmSync, writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { ENVIRONMENTS, LOCAL_D1_ID, TEST } from "../api/environments.ts";

const ROOT = fileURLToPath(new URL("../", import.meta.url));
const API_DIR = fileURLToPath(new URL("../api/", import.meta.url));
/**
 * 產生的種子 SQL 放在 api/.seed（git 不追蹤）。它是 `cf d1 migrations apply` 的另一個 migrations 目錄，記在自己的 d1_seed 表。
 * 種子資料拆成多個檔案：apply 把 1 個檔案當成 1 次查詢，D1 一次查詢最多 100,000 bytes。
 */
const SEED_DIR = ".seed";
/** 本機 D1 的資料：`cf dev` 和本機 D1 的 script 都用 api/.wrangler/state（見 api/package.json）。 */
const LOCAL_D1_STATE = `${API_DIR}.wrangler/state/v3/d1`;

/** 執行指令，失敗就停。指令和參數都來自這個檔案和 environments.ts，沒有外部輸入。 */
function run(cmd: string, args: string[], { capture = false, cwd = API_DIR } = {}): string {
  // Windows 的 pnpm 是 pnpm.cmd，要經過 shell 才找得到。
  const result = spawnSync([cmd, ...args].join(" "), {
    cwd,
    shell: true,
    encoding: "utf8",
    stdio: capture ? ["inherit", "pipe", "inherit"] : "inherit",
  });
  if (result.status !== 0) {
    console.error(`\n✗ ${cmd} ${args.join(" ")} 失敗`);
    process.exit(result.status || 1);
  }
  return result.stdout ?? "";
}

/** 在 api/ 執行的 `cf` 都會讀 cloudflare.config.ts，所以每個指令都帶 `--mode`。 */
const cf = (mode: string, args: string[], capture = false) => run("pnpm", ["exec", "cf", ...args, "--mode", mode], { capture });

/** 對雲端 D1 執行 SQL。SQL 寫成 JSON 檔再用 `--body @檔案` 傳：Windows 上經過 npx 的行內 JSON 會壞掉。 */
function query(d1Id: string, sql: string): { results: Record<string, unknown>[] }[] {
  const body = `${SEED_DIR}/query.json`;
  writeFileSync(`${API_DIR}${body}`, JSON.stringify({ sql }));
  const out = cf(TEST, ["d1", "query", d1Id, "--body", `@${body}`], true);
  try {
    return JSON.parse(out) as { results: Record<string, unknown>[] }[];
  } catch {
    // `cf` 遇到 API 錯誤時 exit code 也可能是 0，所以看輸出判斷。
    console.error(`✗ cf d1 query 的輸出不是 JSON：\n${out}`);
    process.exit(1);
  }
}

/**
 * 刪掉雲端 D1 的全部資料表，包含記錄 migration 的 d1_migrations 和 d1_seed：之後重新套用全部 migration。
 * `_cf_` 開頭是 D1 自己的資料表，不能刪。外鍵延到最後才檢查：全部刪完時不會有違反外鍵的列。
 */
function dropAllTables(d1Id: string) {
  const [listed] = query(
    d1Id,
    "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT GLOB 'sqlite_*' AND name NOT GLOB '_cf_*' ORDER BY rowid",
  );
  const tables = (listed?.results ?? []).map((r) => String(r.name));
  console.log(tables.length === 0 ? "（沒有資料表）" : tables.join("、"));
  if (tables.length === 0) return;
  // 後建立的資料表大多參照先建立的，所以倒過來刪。
  const drops = tables.reverse().map((t) => `DROP TABLE "${t.replaceAll('"', '""')}"`);
  query(d1Id, ["PRAGMA defer_foreign_keys = on", ...drops].join("; "));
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
