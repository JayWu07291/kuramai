// `pnpm deploy:prod` 和 `pnpm deploy:test`：部署新 Worker（api/）到 1 個環境（#146 決定 6、7，#148 決定 4、5）。
// 步驟：① 記錄目前的 Worker 版本 ID ② 記錄 D1 Time Travel 的 bookmark ③ 套用 D1 的 migration ④ 部署 Worker。
// ① ② 是回復用的資料，最後印出回復指令。正式環境只能從乾淨、和 origin 同步的 main 部署。
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { ENVIRONMENTS, PRODUCTION, isEnvironmentName, type EnvironmentName } from "../api/environments.ts";

const API_DIR = fileURLToPath(new URL("../api/", import.meta.url));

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
const cf = (mode: EnvironmentName, args: string[], capture = false) =>
  run("pnpm", ["exec", "cf", ...args, "--mode", mode], { capture });
const git = (args: string[]) => run("git", args, { capture: true, cwd: process.cwd() }).trim();

/** 正式環境只從乾淨、和 origin/main 相同的 main 部署：其他 checkout 會把沒審查的改動送上正式環境（2026-10-26 的事故）。 */
function assertCleanMain() {
  git(["fetch", "--quiet", "origin", "main"]);
  const problems = [
    git(["branch", "--show-current"]) !== "main" && "目前不在 main",
    git(["status", "--porcelain"]) !== "" && "有沒提交的改動",
    git(["rev-parse", "HEAD"]) !== git(["rev-parse", "origin/main"]) && "HEAD 和 origin/main 不同",
  ].filter(Boolean);
  if (problems.length > 0) {
    console.error(`✗ 正式部署要從乾淨、和 origin 同步的 main 執行：${problems.join("、")}。`);
    process.exit(1);
  }
}

/**
 * 目前生效的版本 ID（deployments 的第 1 筆是最新的）。只有 Worker 不存在（API 錯誤 10007）時是 undefined；
 * 其他查詢失敗就停，不在沒有回復資料的情況下部署。`cf` 遇到 API 錯誤時 exit code 也可能是 0，所以看輸出判斷。
 */
function currentVersionId(worker: EnvironmentName): string | undefined {
  const result = spawnSync(`pnpm exec cf workers deployments list --worker ${worker} --mode ${worker}`, {
    cwd: API_DIR,
    shell: true,
    encoding: "utf8",
  });
  try {
    const { deployments } = JSON.parse(result.stdout) as { deployments: { versions: { version_id: string; percentage: number }[] }[] };
    return deployments[0]?.versions.find((v) => v.percentage === 100)?.version_id;
  } catch {
    if (`${result.stdout}${result.stderr}`.includes("[10007]")) return undefined;
    console.error(`✗ 讀不到 ${worker} 目前的版本：\n${result.stdout}${result.stderr}`);
    process.exit(1);
  }
}

const name = process.argv[2] ?? "";
if (!isEnvironmentName(name)) {
  console.error(`用法：node scripts/deploy.ts <${Object.keys(ENVIRONMENTS).join("|")}>`);
  process.exit(1);
}
const env = ENVIRONMENTS[name];

if (name === PRODUCTION) assertCleanMain();
console.log(`▶ 部署 ${git(["branch", "--show-current"]) || "(detached)"} @ ${git(["rev-parse", "--short", "HEAD"])} 到 ${name}`);

console.log("\n▶ ① 目前的 Worker 版本");
const previousVersion = currentVersionId(name);
console.log(previousVersion ?? "（還沒部署過）");

console.log("\n▶ ② D1 Time Travel 的 bookmark");
const { bookmark } = JSON.parse(cf(name, ["d1", "time-travel", "get-bookmark", env.d1Id], true)) as { bookmark: string };
console.log(bookmark);

console.log("\n▶ ③ 套用 D1 的 migration");
cf(name, ["d1", "migrations", "apply", env.d1Id, "--dir", "migrations"]);

console.log("\n▶ ④ 部署 Worker");
cf(name, ["deploy"]);

console.log(`\n✓ 已部署到 ${env.url}`);
console.log("回復用的資料（docs/agents/cloudflare-cli.md 的 Rollback）：");
if (previousVersion) {
  console.log(
    `  Worker：pnpm exec cf workers deployments create --worker ${name} --strategy percentage --versions '[{"version_id":"${previousVersion}","percentage":100}]'`,
  );
}
console.log(`  D1（先問使用者）：pnpm exec cf d1 time-travel restore ${env.d1Id} --bookmark ${bookmark}`);
