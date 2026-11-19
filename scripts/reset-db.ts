// `pnpm api:db:reset:local` 和 `pnpm api:db:reset:test`：把新 Worker 的 D1 重設成種子資料（#168、#208，#148 決定 2）。
// 步驟：① 用規則套件產生種子資料的送出（go run ./cmd/seed） ② 清空 D1 ③ 套用 api/migrations ④ 把送出依序送到 `POST /api/commit`。
// 種子資料走真的寫入路徑：Worker 的格式檢查和月彙總也跑過 1 次。重設後的帳本版本號等於送出的數目。
// 只收本機（local）和測試環境：正式環境的資料是真的，這個 script 不碰它。
import { spawn, type ChildProcess, spawnSync } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { parseEnv } from "node:util";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { ENVIRONMENTS, LOCAL_D1_ID, TEST } from "../api/environments.ts";
import { firstFreePort, RESET_API_PORTS } from "./dev-ports.ts";
import { API_DIR, cf, run } from "./run.ts";

const ROOT = fileURLToPath(new URL("../", import.meta.url));
/** 本機 D1 的資料：`cf dev` 和本機 D1 的 script 都用 api/.wrangler/state（見 api/package.json）。 */
const LOCAL_D1_STATE = `${API_DIR}.wrangler/state/v3/d1`;
/** 本機 `cf dev` 的設定：重設用現有的 ACCESS_DEV_BYPASS 送出，不經過 Access。 */
const DEV_VARS = `${API_DIR}.dev.vars`;
/**
 * 測試環境的 service token（git 不追蹤，#200 決定 5）：ACCESS_CLIENT_ID 和 ACCESS_CLIENT_SECRET。
 * 重設指令用它通過 kuramai-test 的 Access 應用程式的「Service Auth」policy。
 * Worker 的秘密資料 ACCESS_SERVICE_CLIENT_ID 等於 ACCESS_CLIENT_ID，JWT 沒有 email 時才放行（api/src/access.ts）。
 */
const RESET_VARS = `${API_DIR}.reset.vars`;

/** 產生的送出和 `cf d1 query` 的 body 檔放在暫存目錄，結束時刪掉。 */
const WORK_DIR = mkdtempSync(join(tmpdir(), "kuramai-reset-"));
process.on("exit", () => rmSync(WORK_DIR, { recursive: true, force: true }));

/** 失敗時印出原因，結束 script（exit 時刪掉暫存目錄）。 */
function fail(message: string): never {
  console.error(`✗ ${message}`);
  process.exit(1);
}

/**
 * 對雲端 D1 執行 SQL，回傳最後一個語句的結果列。SQL 寫成 JSON 檔再用 `--body @檔案` 傳：Windows 上經過 npx 的行內 JSON 會壞掉。
 * 輸出是 `[{ results, success, meta }]`（每個語句 1 個，2026-11-12 對 kuramai-test 查過）。讀不懂就停，不當成沒有資料。
 */
function query(d1Id: string, sql: string): Record<string, unknown>[] {
  const body = join(WORK_DIR, "query.json");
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
  if (!last || last.success !== true || !Array.isArray(last.results)) fail(`讀不懂 cf d1 query 的輸出：\n${out}`);
  return last.results as Record<string, unknown>[];
}

const LIST_TABLES =
  "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT GLOB 'sqlite_*' AND name NOT GLOB '_cf_*' ORDER BY rowid";

/**
 * 刪掉雲端 D1 的全部資料表，包含記錄 migration 的 d1_migrations：之後重新套用全部 migration。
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
  if (left.length > 0) fail(`清空後還有資料表：${left.join("、")}`);
}

type Commit = { commitId: string; ledgerVersion: number };

/**
 * 把送出依序送到 `${base}/api/commit`。任何一個不是 200 就停下，印出 Worker 的錯誤和 hint。
 * 回傳 false 表示失敗：呼叫方先收尾（例如停掉 `cf dev`）再結束。
 */
async function sendCommits(base: string, headers: Record<string, string>, commits: Commit[], hint: string): Promise<boolean> {
  for (const [i, commit] of commits.entries()) {
    const started = Date.now();
    let res: Response;
    try {
      res = await fetch(`${base}/api/commit`, {
        method: "POST",
        headers: { ...headers, "Content-Type": "application/json" },
        body: JSON.stringify(commit),
      });
    } catch (err) {
      console.error(`✗ 第 ${i + 1} 個送出連不上 Worker：${String(err)}\n${hint}`);
      return false;
    }
    const text = await res.text();
    if (res.status !== 200) {
      console.error(`✗ 第 ${i + 1} 個送出（ledgerVersion ${commit.ledgerVersion}）回 ${res.status}：\n${text}\n${hint}`);
      return false;
    }
    console.log(`  第 ${i + 1}/${commits.length} 個送出：${text}（${Date.now() - started} ms）`);
  }
  return true;
}

const target = process.argv[2] ?? "";
if (target !== "local" && target !== TEST) fail(`用法：node scripts/reset-db.ts <local|${TEST}>。正式環境不能重設。`);

// 先檢查送出需要的設定，沒有就在清空 D1 之前停下。
let accessHeaders: Record<string, string> = {};
if (target === TEST) {
  if (!existsSync(RESET_VARS)) {
    fail(`找不到 ${RESET_VARS}。建立方式：
  1. 在 Cloudflare Zero Trust 建立 service token，記下 Client ID 和 Client Secret（Secret 只顯示 1 次）。
  2. 在 ${TEST} 的 Access 應用程式加上「Service Auth」policy，只放這個 service token。
  3. 把 Worker 的秘密資料 ACCESS_SERVICE_CLIENT_ID 設成 Client ID（只設在 ${TEST}）。
  4. 建立這個檔案（git 不追蹤），2 行：ACCESS_CLIENT_ID=<Client ID> 和 ACCESS_CLIENT_SECRET=<Client Secret>
詳細步驟見 docs/agents/cloudflare-cli.md 的「Seed data and reset」。`);
  }
  const vars = parseEnv(readFileSync(RESET_VARS, "utf8"));
  if (!vars.ACCESS_CLIENT_ID || !vars.ACCESS_CLIENT_SECRET) fail(`${RESET_VARS} 要有 ACCESS_CLIENT_ID 和 ACCESS_CLIENT_SECRET`);
  accessHeaders = { "CF-Access-Client-Id": vars.ACCESS_CLIENT_ID, "CF-Access-Client-Secret": vars.ACCESS_CLIENT_SECRET };
} else if (!existsSync(DEV_VARS) || !/^\s*ACCESS_DEV_BYPASS\s*=\s*"?true"?\s*$/m.test(readFileSync(DEV_VARS, "utf8"))) {
  fail(`${DEV_VARS} 要有 ACCESS_DEV_BYPASS=true：本機重設不經過 Access 送出種子資料（見 docs/agents/cloudflare-cli.md 的「Local run」）`);
}

console.log("▶ ① 產生種子資料的送出");
const seedFile = join(WORK_DIR, "seed.json");
run("go", ["run", "./cmd/seed", "-out", seedFile], { cwd: ROOT });
const commits = JSON.parse(readFileSync(seedFile, "utf8")) as Commit[];

if (target === "local") {
  console.log("\n▶ ② 清空本機 D1");
  try {
    rmSync(LOCAL_D1_STATE, { recursive: true, force: true });
  } catch (err) {
    // `cf dev` 開著時 Windows 鎖住資料庫檔案。
    fail(`刪不掉 ${LOCAL_D1_STATE}：先停掉 pnpm api:dev 再重設。\n${String(err)}`);
  }
  console.log("\n▶ ③ 套用 migration");
  cf("development", ["d1", "migrations", "apply", LOCAL_D1_ID, "--local", "--dir", "migrations", "--persist-to", ".wrangler/state"]);
  console.log("\n▶ ④ 送出種子資料");
  const port = await firstFreePort(RESET_API_PORTS);
  const dev = startDev(port);
  let ok = false;
  try {
    await waitUntilUp(`http://localhost:${port}`, dev);
    ok = await sendCommits(`http://localhost:${port}`, {}, commits, "本機的 Worker 擋下種子資料：先跑 pnpm check 找原因。");
  } catch (err) {
    console.error(`✗ ${err instanceof Error ? err.message : String(err)}`);
  } finally {
    stopDev(dev);
  }
  if (!ok) process.exit(1);
  console.log(`\n✓ 本機 D1 已重設成種子資料，帳本版本號 ${commits.length}。cf dev 已停止。`);
} else {
  const { d1Id, url } = ENVIRONMENTS[TEST];
  console.log(`\n▶ ② 清空 ${TEST} 的 D1`);
  dropAllTables(d1Id);
  console.log("\n▶ ③ 套用 migration");
  cf(TEST, ["d1", "migrations", "apply", d1Id, "--dir", "migrations"]);
  console.log("\n▶ ④ 送出種子資料");
  const hint = `${TEST} 的 Worker 可能還是別的分支的程式：先部署目前的分支（pnpm deploy:test），再重跑 pnpm api:db:reset:test。重跑會從清空開始。`;
  if (!(await sendCommits(url, accessHeaders, commits, hint))) process.exit(1);
  console.log(`\n✓ ${url} 的 D1 已重設成種子資料，帳本版本號 ${commits.length}`);
}

/**
 * 在 api/ 用開發用以外的 port 啟動 `cf dev`：開著的 `pnpm api:dev` 不受影響。直接用 Node 執行 `cf`，不經過 pnpm 和 shell，
 * 停止時才拿得到整個程序樹的根。
 */
function startDev(port: number): ChildProcess {
  const bin = fileURLToPath(new URL("../node_modules/cf/bin/cf", import.meta.url));
  console.log(`  cf dev：http://localhost:${port}`);
  // `cf dev` 沒有 --inspector-port（docs/agents/cloudflare-cli.md）。
  return spawn(process.execPath, [bin, "dev", "--mode", "development", "--port", String(port)], {
    cwd: API_DIR,
    stdio: ["ignore", "ignore", "inherit"],
    // Windows 以外：自成一個程序群組，停止時對整個群組送訊號。
    detached: process.platform !== "win32",
  });
}

/** 等 `cf dev` 回應任何 HTTP 請求，最多 60 秒。`cf dev` 先結束時就停。 */
async function waitUntilUp(base: string, dev: ChildProcess) {
  const deadline = Date.now() + 60_000;
  while (Date.now() < deadline) {
    if (dev.exitCode !== null) throw new Error(`cf dev 啟動失敗（exit code ${dev.exitCode}）`);
    try {
      await fetch(`${base}/api/monthly-summary?month=2000-01`);
      return;
    } catch {
      await new Promise((r) => setTimeout(r, 500));
    }
  }
  throw new Error("cf dev 60 秒內沒有回應");
}

/**
 * 停掉 `cf dev` 的整個程序樹。Windows 上只停 `cf` 時，底下的 `cf-wrangler.js` 和 `workerd.exe` 繼續執行，
 * port 和 api/.wrangler/state 都留著被占用（docs/agents/cloudflare-cli.md），所以用 `taskkill /T` 停整棵樹。
 */
function stopDev(dev: ChildProcess) {
  if (dev.exitCode !== null || dev.pid === undefined) return;
  if (process.platform === "win32") {
    spawnSync("taskkill", ["/pid", String(dev.pid), "/T", "/F"], { stdio: "ignore" });
  } else {
    process.kill(-dev.pid, "SIGTERM");
  }
}
