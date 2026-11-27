import { execFileSync, spawnSync, type SpawnSyncOptionsWithStringEncoding, type SpawnSyncReturns } from "node:child_process";
import { fileURLToPath } from "node:url";

export const ROOT = fileURLToPath(new URL("../", import.meta.url));
export const API_DIR = fileURLToPath(new URL("../api/", import.meta.url));
export const CF_BIN = fileURLToPath(new URL("../node_modules/cf/bin/cf", import.meta.url));

export const repoFiles = () =>
  execFileSync("git", ["ls-files", "--cached", "--others", "--exclude-standard"], { encoding: "utf8" }).split(/\r?\n/);

export type RunOptions = { capture?: boolean; cwd?: string; env?: Record<string, string> };

function exitOnFailure(result: SpawnSyncReturns<string>, command: string): string {
  if (result.status !== 0) {
    if (result.error) console.error(result.error.message);
    console.error(`\n✗ ${command} 失敗`);
    process.exit(result.status || 1);
  }
  return result.stdout ?? "";
}

const spawnOptions = ({ capture = false, cwd = API_DIR, env = {} }: RunOptions): SpawnSyncOptionsWithStringEncoding => ({
  cwd,
  env: { ...process.env, ...env },
  encoding: "utf8",
  stdio: capture ? ["inherit", "pipe", "inherit"] : "inherit",
});

export function run(cmd: string, args: string[], options: RunOptions = {}): string {
  return exitOnFailure(spawnSync(cmd, args, spawnOptions(options)), [cmd, ...args].join(" "));
}

const SHELL_SAFE = /^[\w.:/=@-]+$/;

export function pnpm(args: string[], options: RunOptions = {}): string {
  const unsafe = args.find((a) => !SHELL_SAFE.test(a));
  if (unsafe !== undefined) throw new Error(`pnpm 的參數經過 shell，不能有空白或 shell 符號：${JSON.stringify(unsafe)}`);
  const command = ["pnpm", ...args].join(" ");
  return exitOnFailure(spawnSync(command, { ...spawnOptions({ cwd: ROOT, ...options }), shell: true }), command);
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

function cfCommand(mode: string, args: string[]) {
  const withMode = [...args, "--mode", mode];
  return { argv: [CF_BIN, ...withMode], label: ["cf", ...withMode].join(" ") };
}

export const cf = (mode: string, args: string[]) => {
  const { argv, label } = cfCommand(mode, args);
  exitOnFailure(spawnSync(process.execPath, argv, spawnOptions({})), label);
};

export function cfJson(mode: string, args: string[], allowedCodes: number[] = []): unknown {
  const { argv, label: command } = cfCommand(mode, args);
  const { status, stdout, stderr } = spawnSync(process.execPath, argv, { cwd: API_DIR, encoding: "utf8" });
  try {
    return readCfJson({ status, stdout, stderr }, allowedCodes);
  } catch (err) {
    console.error(`\n✗ ${command}：${err instanceof Error ? err.message : String(err)}`);
    process.exit(1);
  }
}
