import { spawnSync } from "node:child_process";
import { ENVIRONMENTS, PRODUCTION, isEnvironmentName, type EnvironmentName } from "../api/environments.ts";
import { API_DIR, cf, run } from "./run.ts";

const git = (args: string[]) => run("git", args, { capture: true, cwd: process.cwd() }).trim();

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
