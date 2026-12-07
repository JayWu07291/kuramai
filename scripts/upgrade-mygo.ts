import { existsSync } from "node:fs";
import { join } from "node:path";
import { ROOT, run } from "./run.ts";

export const MYGO_MODULE = "github.com/egoist/mygo";
export const MYGO_TOOL = "github.com/egoist/mygo/cmd/mygo";
export const VERSION_PATTERN = /^v\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$/;

export type UpgradeOptions = {
  version: string;
  dryRun: boolean;
  lang: "en" | "zh";
};

export type CommandStep = {
  label: string;
  cmd: string;
  args: string[];
};

export function parseUpgradeArgs(argv: string[]): UpgradeOptions {
  let version = "";
  let dryRun = false;
  let lang: "en" | "zh" = "en";

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--dry-run") {
      dryRun = true;
    } else if (arg === "--lang") {
      const next = argv[++i];
      if (next !== "en" && next !== "zh") {
        throw new Error(`--lang 只接受 en 或 zh，收到 ${JSON.stringify(next ?? "")}`);
      }
      lang = next;
    } else if (arg.startsWith("--lang=")) {
      const val = arg.slice("--lang=".length);
      if (val !== "en" && val !== "zh") {
        throw new Error(`--lang 只接受 en 或 zh，收到 ${JSON.stringify(val)}`);
      }
      lang = val;
    } else if (arg.startsWith("-")) {
      throw new Error(`不認得的旗標 ${arg}`);
    } else if (version === "") {
      version = arg;
    } else {
      throw new Error(`多餘的參數 ${arg}`);
    }
  }

  if (!VERSION_PATTERN.test(version)) {
    throw new Error("用法：node scripts/upgrade-mygo.ts <vX.Y.Z[-prerelease]> [--lang en|zh] [--dry-run]");
  }

  return { version, dryRun, lang };
}

export function buildUpgradePlan({ version, lang }: Pick<UpgradeOptions, "version" | "lang">): CommandStep[] {
  return [
    { label: `升級 ${MYGO_MODULE}@${version}`, cmd: "go", args: ["get", `${MYGO_MODULE}@${version}`] },
    { label: `同步 CLI tool ${MYGO_TOOL}@${version}`, cmd: "go", args: ["get", "-tool", `${MYGO_TOOL}@${version}`] },
    { label: "整理 go.mod 與 go.sum", cmd: "go", args: ["mod", "tidy"] },
    { label: "安裝／更新官方 MyGo Skills", cmd: "go", args: ["tool", "mygo", "install-skills"] },
    { label: `預熱新版本文件查詢快取（${lang}）`, cmd: "go", args: ["run", "./cmd/mygodocs", "warmup", "--rebuild", "--lang", lang] },
  ];
}

function printNextSteps(version: string) {
  console.log(`\n✓ 已將 MyGo 對齊至 ${version} 並更新官方 Skills 與文件查詢快取。`);
  console.log("\n建議後續檢查：");
  console.log("  1. 預覽 UI 遷移差異：go tool mygo migrate-ui .");
  console.log("  2. 執行靜態與 UI 檢查：go tool mygo vet ./...");
  if (existsSync(join(ROOT, "app/mygo-fixes.patch"))) {
    console.log("  3. 核對本機 patch：確認 app/mygo-fixes.patch 對新版本仍適用或已上游化");
  }
  console.log("  4. 執行完整驗證：pnpm check");
}

function main(argv: string[]) {
  let options: UpgradeOptions;
  try {
    options = parseUpgradeArgs(argv);
  } catch (err) {
    console.error(err instanceof Error ? err.message : String(err));
    process.exit(1);
  }

  const plan = buildUpgradePlan(options);
  for (const step of plan) {
    console.log(`\n▶ ${step.label}`);
    if (options.dryRun) {
      console.log(`  [dry-run] ${step.cmd} ${step.args.join(" ")}`);
      continue;
    }
    run(step.cmd, step.args, { cwd: ROOT });
  }
  printNextSteps(options.version);
}

if (import.meta.main) main(process.argv.slice(2));
