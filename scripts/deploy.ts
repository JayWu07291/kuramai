import { ENVIRONMENTS, PRODUCTION, isEnvironmentName, type EnvironmentName } from "../api/environments.ts";
import { cf, cfJson, run } from "./run.ts";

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

type Deployments = { deployments: { versions: { version_id: string; percentage: number }[] }[] };

function currentVersionId(worker: EnvironmentName): string | undefined {
  const out = cfJson(worker, ["workers", "deployments", "list", "--worker", worker], [10007]) as Partial<Deployments> | undefined;
  if (out === undefined) return undefined;
  if (!Array.isArray(out.deployments)) {
    console.error(`✗ cf workers deployments list 的輸出沒有 deployments：\n${JSON.stringify(out)}`);
    process.exit(1);
  }
  return out.deployments[0]?.versions.find((v) => v.percentage === 100)?.version_id;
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
const bookmarkOut = cfJson(name, ["d1", "time-travel", "get-bookmark", env.d1Id]) as { bookmark?: unknown };
const bookmark = bookmarkOut.bookmark;
if (typeof bookmark !== "string") {
  console.error(`✗ cf d1 time-travel get-bookmark 的輸出沒有 bookmark：\n${JSON.stringify(bookmarkOut)}`);
  process.exit(1);
}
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
