import { pnpm, ROOT, run } from "./run.ts";

const sh = (cmd: string, args: string[], options: { capture?: boolean; env?: Record<string, string> } = {}) =>
  run(cmd, args, { cwd: ROOT, ...options });

function gofmt() {
  const dirs = sh("go", ["list", "-f", "{{.Dir}}", "./..."], { capture: true }).split(/\r?\n/).filter(Boolean);
  const unformatted = sh("gofmt", ["-l", ...dirs], { capture: true }).trim();
  if (unformatted) {
    console.error(`這些檔案要執行 gofmt -w：\n${unformatted}`);
    process.exit(1);
  }
}

function golangciLint() {
  const bin = process.env.GOLANGCI_LINT;
  if (bin) sh(bin, ["run", "./..."]);
  else sh("go", ["tool", "-modfile=tools/go.mod", "golangci-lint", "run", "./..."]);
}

const steps: [string, () => void][] = [
  ["tsc", () => pnpm(["typecheck"])],
  ["comments", () => sh(process.execPath, ["scripts/comments.ts"])],
  ["Vitest", () => pnpm(["test"])],
  ["gofmt", gofmt],
  ["golangci-lint", golangciLint],
  ["go vet", () => sh("go", ["vet", "./..."])],
  ["go test", () => sh("go", ["test", "./..."])],
  ["GOOS=windows go build", () => sh("go", ["build", "./..."], { env: { GOOS: "windows" } })],
];

for (const [name, step] of steps) {
  console.log(`\n▶ ${name}`);
  step();
}
console.log("\n✓ pnpm check 全部通過");
