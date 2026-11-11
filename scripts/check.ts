// `pnpm check`：開 PR 前和 CI 跑同一組檢查，依序執行，第一個失敗就停。
// 用 Node 寫，不寫成 package.json 的一行指令：pnpm 在 Windows 用 cmd 執行 script，
// `GOOS=windows go build` 和 `$(gofmt -l …)` 在 cmd 不能用。
import { spawnSync } from "node:child_process";

/** 執行一個指令，失敗就結束 `pnpm check`。回傳 stdout（capture 時）。 */
function run(cmd: string, args: string[], { env = {}, capture = false } = {}): string {
  const options = {
    stdio: capture ? ["inherit", "pipe", "inherit"] : "inherit",
    env: { ...process.env, ...env },
    encoding: "utf8",
  } as const;
  // pnpm 在 Windows 是 pnpm.cmd，要經過 shell 才找得到。指令都是固定字串，沒有外部輸入。
  const result =
    cmd === "pnpm"
      ? spawnSync([cmd, ...args].join(" "), { ...options, shell: true })
      : spawnSync(cmd, args, options);
  if (result.status !== 0) {
    if (result.error) console.error(result.error.message);
    console.error(`\n✗ ${cmd} ${args.join(" ")} 失敗`);
    process.exit(result.status || 1);
  }
  return result.stdout ?? "";
}

/** gofmt -l 只列出沒排版的檔案，不回傳失敗，所以有輸出就算失敗。 */
function gofmt() {
  // 只檢查 module 中的套件目錄：gofmt -l . 會掃進 node_modules 和 .claude/worktrees。
  const dirs = run("go", ["list", "-f", "{{.Dir}}", "./..."], { capture: true }).split(/\r?\n/).filter(Boolean);
  const unformatted = run("gofmt", ["-l", ...dirs], { capture: true }).trim();
  if (unformatted) {
    console.error(`這些檔案要執行 gofmt -w：\n${unformatted}`);
    process.exit(1);
  }
}

const steps: [string, () => void][] = [
  ["tsc", () => run("pnpm", ["typecheck"])],
  ["Vitest", () => run("pnpm", ["test"])],
  ["gofmt", gofmt],
  // 版本釘在 tools/go.mod，不放進主 module 的依賴。
  ["golangci-lint", () => run("go", ["tool", "-modfile=tools/go.mod", "golangci-lint", "run", "./..."])],
  ["go vet", () => run("go", ["vet", "./..."])],
  ["go test", () => run("go", ["test", "./..."])],
  // Windows APP 要能建置；在 ubuntu 的 CI 也檢查得到。
  ["GOOS=windows go build", () => run("go", ["build", "./..."], { env: { GOOS: "windows" } })],
];

for (const [name, step] of steps) {
  console.log(`\n▶ ${name}`);
  step();
}
console.log("\n✓ pnpm check 全部通過");
