import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";

export const API_DIR = fileURLToPath(new URL("../api/", import.meta.url));

export function run(cmd: string, args: string[], { capture = false, cwd = API_DIR } = {}): string {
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

export const cf = (mode: string, args: string[], capture = false) => run("pnpm", ["exec", "cf", ...args, "--mode", mode], { capture });
