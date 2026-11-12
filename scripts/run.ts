// scripts/deploy.ts 和 scripts/reset-db.ts 共用的執行指令的方式。
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";

/** 新 Worker 的目錄：在這裡執行的 `cf` 會讀 cloudflare.config.ts。 */
export const API_DIR = fileURLToPath(new URL("../api/", import.meta.url));

/** 執行指令，失敗就停。指令和參數都來自呼叫的 script 和 environments.ts，沒有外部輸入。 */
export function run(cmd: string, args: string[], { capture = false, cwd = API_DIR } = {}): string {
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
export const cf = (mode: string, args: string[], capture = false) => run("pnpm", ["exec", "cf", ...args, "--mode", mode], { capture });
