import { spawn, type ChildProcess, spawnSync } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { parseEnv } from "node:util";
import { join } from "node:path";
import { ENVIRONMENTS, LOCAL_D1_ID, TEST } from "../api/environments.ts";
import { firstFreePort, RESET_API_PORTS } from "./dev-ports.ts";
import { API_DIR, CF_BIN, cf, cfJson, ROOT, run } from "./run.ts";

const LOCAL_D1_STATE = `${API_DIR}.cloudflare/state/v3/d1`;
const DEV_VARS = `${API_DIR}.dev.vars`;
const RESET_VARS = `${API_DIR}.reset.vars`;

function fail(message: string): never {
  console.error(`✗ ${message}`);
  process.exit(1);
}

function readCredentials(source: Record<string, string | undefined>): { id: string; secret: string } {
  return {
    id: source.ACCESS_CLIENT_ID?.trim() ?? "",
    secret: source.ACCESS_CLIENT_SECRET?.trim() ?? "",
  };
}

function toAccessHeaders(id: string, secret: string): Record<string, string> {
  return { "CF-Access-Client-Id": id, "CF-Access-Client-Secret": secret };
}

export function loadTestAccessHeaders(
  env: NodeJS.ProcessEnv = process.env,
  resetVarsPath: string = RESET_VARS,
): Record<string, string> {
  const fromEnv = readCredentials(env);
  if (fromEnv.id || fromEnv.secret) {
    if (!fromEnv.id || !fromEnv.secret) {
      throw new Error("環境變數 ACCESS_CLIENT_ID 和 ACCESS_CLIENT_SECRET 必須同時設定");
    }
    return toAccessHeaders(fromEnv.id, fromEnv.secret);
  }
  if (!existsSync(resetVarsPath)) {
    throw new Error(`找不到環境變數 ACCESS_CLIENT_ID / ACCESS_CLIENT_SECRET，也找不到 ${resetVarsPath}。設定方式：
  1. 在 Cloudflare Zero Trust 建立 service token，記下 Client ID 和 Client Secret（Secret 只顯示 1 次）。
  2. 在 ${TEST} 的 Access 應用程式加上「Service Auth」policy，只放這個 service token。
  3. 把 Worker 的秘密資料 ACCESS_SERVICE_CLIENT_ID 設成 Client ID（只設在 ${TEST}）。
  4. 執行時透過環境變數注入（例如 op run），或建立 ${resetVarsPath}（git 不追蹤），寫入 ACCESS_CLIENT_ID=<Client ID> 和 ACCESS_CLIENT_SECRET=<Client Secret>。
詳細步驟見 docs/agents/cloudflare-cli.md 的「Seed data and reset」。`);
  }
  const fromFile = readCredentials(parseEnv(readFileSync(resetVarsPath, "utf8")));
  if (!fromFile.id || !fromFile.secret) {
    throw new Error(`${resetVarsPath} 要有 ACCESS_CLIENT_ID 和 ACCESS_CLIENT_SECRET`);
  }
  return toAccessHeaders(fromFile.id, fromFile.secret);
}

function query(workDir: string, d1Id: string, sql: string): Record<string, unknown>[] {
  const body = join(workDir, "query.json");
  writeFileSync(body, JSON.stringify({ sql }));
  const out = cfJson(TEST, ["d1", "query", d1Id, "--body", `@${body}`]);
  const last = Array.isArray(out) ? (out.at(-1) as { results?: unknown } | undefined) : undefined;
  if (!last || !Array.isArray(last.results)) fail(`讀不懂 cf d1 query 的輸出：\n${JSON.stringify(out)}`);
  return last.results as Record<string, unknown>[];
}

const LIST_TABLES =
  "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT GLOB 'sqlite_*' AND name NOT GLOB '_cf_*' ORDER BY rowid";

function dropAllTables(workDir: string, d1Id: string) {
  const tables = query(workDir, d1Id, LIST_TABLES).map((r) => String(r.name));
  console.log(tables.length === 0 ? "（沒有資料表）" : tables.join("、"));
  if (tables.length === 0) return;
  const drops = tables.reverse().map((t) => `DROP TABLE "${t.replaceAll('"', '""')}"`);
  query(workDir, d1Id, ["PRAGMA defer_foreign_keys = on", ...drops].join("; "));
  const left = query(workDir, d1Id, LIST_TABLES).map((r) => String(r.name));
  if (left.length > 0) fail(`清空後還有資料表：${left.join("、")}`);
}

type Commit = { commitId: string; ledgerVersion: number };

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

async function main() {
  const target = process.argv[2] ?? "";
  if (target !== "local" && target !== TEST) fail(`用法：node scripts/reset-db.ts <local|${TEST}>。正式環境不能重設。`);

  let accessHeaders: Record<string, string> = {};
  if (target === TEST) {
    try {
      accessHeaders = loadTestAccessHeaders();
    } catch (err) {
      fail(err instanceof Error ? err.message : String(err));
    }
  } else if (!existsSync(DEV_VARS) || !/^\s*ACCESS_DEV_BYPASS\s*=\s*"?true"?\s*$/m.test(readFileSync(DEV_VARS, "utf8"))) {
    fail(`${DEV_VARS} 要有 ACCESS_DEV_BYPASS=true：本機重設不經過 Access 送出種子資料（見 docs/agents/cloudflare-cli.md 的「Local run」）`);
  }

  const workDir = mkdtempSync(join(tmpdir(), "kuramai-reset-"));
  process.on("exit", () => rmSync(workDir, { recursive: true, force: true }));

  console.log("▶ ① 產生種子資料的送出");
  const seedFile = join(workDir, "seed.json");
  run("go", ["run", "./cmd/seed", "-out", seedFile], { cwd: ROOT });
  const commits = JSON.parse(readFileSync(seedFile, "utf8")) as Commit[];

  if (target === "local") {
    console.log("\n▶ ② 清空本機 D1");
    try {
      rmSync(LOCAL_D1_STATE, { recursive: true, force: true });
    } catch (err) {
      fail(`刪不掉 ${LOCAL_D1_STATE}：先停掉 pnpm api:dev 再重設。\n${String(err)}`);
    }
    console.log("\n▶ ③ 套用 migration");
    cf("development", ["d1", "migrations", "apply", LOCAL_D1_ID, "--local", "--dir", "migrations"]);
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
    dropAllTables(workDir, d1Id);
    console.log("\n▶ ③ 套用 migration");
    cf(TEST, ["d1", "migrations", "apply", d1Id, "--dir", "migrations"]);
    console.log("\n▶ ④ 送出種子資料");
    const hint = `${TEST} 的 Worker 可能還是別的分支的程式：先部署目前的分支（pnpm deploy:test），再重跑 pnpm api:db:reset:test。重跑會從清空開始。`;
    if (!(await sendCommits(url, accessHeaders, commits, hint))) process.exit(1);
    console.log(`\n✓ ${url} 的 D1 已重設成種子資料，帳本版本號 ${commits.length}`);
  }
}

if (import.meta.main) await main();

function startDev(port: number): ChildProcess {
  console.log(`  cf dev：http://localhost:${port}`);
  return spawn(process.execPath, [CF_BIN, "dev", "--mode", "development", "--port", String(port)], {
    cwd: API_DIR,
    stdio: ["ignore", "ignore", "inherit"],
    detached: process.platform !== "win32",
  });
}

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

function stopDev(dev: ChildProcess) {
  if (dev.exitCode !== null || dev.pid === undefined) return;
  if (process.platform === "win32") {
    spawnSync("taskkill", ["/pid", String(dev.pid), "/T", "/F"], { stdio: "ignore" });
  } else {
    process.kill(-dev.pid, "SIGTERM");
  }
}
