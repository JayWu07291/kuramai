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

export type CfOutput = { status: number | null; stdout: string; stderr: string };

const reportsApiFailure = (v: unknown) =>
  typeof v === "object" &&
  v !== null &&
  (("success" in v && v.success === false) || ("errors" in v && Array.isArray(v.errors) && v.errors.length > 0));

export function readCfJson({ status, stdout, stderr }: CfOutput, allowedCodes: number[] = []): unknown {
  if (stderr.includes("APIError")) {
    const codes = [...stderr.matchAll(/\[(\d+)\]/g)].map((m) => Number(m[1]));
    if (codes.length > 0 && codes.every((c) => allowedCodes.includes(c))) return undefined;
    throw new Error(`cf 回了 API 錯誤：\n${stderr}`);
  }
  if (status !== 0) throw new Error(`cf 失敗（exit code ${status}）：\n${stdout}${stderr}`);
  let json: unknown;
  try {
    json = JSON.parse(stdout);
  } catch {
    throw new Error(`cf 的輸出不是 JSON：\n${stdout}${stderr}`);
  }
  if ((Array.isArray(json) ? json : [json]).some(reportsApiFailure)) throw new Error(`cf 回了 API 錯誤：\n${stdout}`);
  return json;
}

const cfCommand = (mode: string, args: string[]) => ["pnpm", "exec", "cf", ...args, "--mode", mode];

export const cf = (mode: string, args: string[]) => {
  const [cmd, ...rest] = cfCommand(mode, args);
  run(cmd, rest);
};

export function cfJson(mode: string, args: string[], allowedCodes: number[] = []): unknown {
  const command = cfCommand(mode, args).join(" ");
  const { status, stdout, stderr } = spawnSync(command, { cwd: API_DIR, shell: true, encoding: "utf8" });
  try {
    return readCfJson({ status, stdout, stderr }, allowedCodes);
  } catch (err) {
    console.error(`\n✗ ${command}：${err instanceof Error ? err.message : String(err)}`);
    process.exit(1);
  }
}
