import { spawnSync, type SpawnSyncOptionsWithStringEncoding } from "node:child_process";

function run(cmd: string, args: string[], { env = {}, capture = false } = {}): string {
  const options: SpawnSyncOptionsWithStringEncoding = {
    stdio: capture ? ["inherit", "pipe", "inherit"] : "inherit",
    env: { ...process.env, ...env },
    encoding: "utf8",
  };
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

function gofmt() {
  const dirs = run("go", ["list", "-f", "{{.Dir}}", "./..."], { capture: true }).split(/\r?\n/).filter(Boolean);
  const unformatted = run("gofmt", ["-l", ...dirs], { capture: true }).trim();
  if (unformatted) {
    console.error(`這些檔案要執行 gofmt -w：\n${unformatted}`);
    process.exit(1);
  }
}

function golangciLint() {
  const bin = process.env.GOLANGCI_LINT;
  if (bin) run(bin, ["run", "./..."]);
  else run("go", ["tool", "-modfile=tools/go.mod", "golangci-lint", "run", "./..."]);
}

const steps: [string, () => void][] = [
  ["tsc", () => run("pnpm", ["typecheck"])],
  ["comments", () => run(process.execPath, ["scripts/comments.ts"])],
  ["Vitest", () => run("pnpm", ["test"])],
  ["gofmt", gofmt],
  ["golangci-lint", golangciLint],
  ["go vet", () => run("go", ["vet", "./..."])],
  ["go test", () => run("go", ["test", "./..."])],
  ["GOOS=windows go build", () => run("go", ["build", "./..."], { env: { GOOS: "windows" } })],
];

for (const [name, step] of steps) {
  console.log(`\n▶ ${name}`);
  step();
}
console.log("\n✓ pnpm check 全部通過");
