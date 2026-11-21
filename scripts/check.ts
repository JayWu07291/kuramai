import { pnpm, ROOT, run, type RunOptions } from "./run.ts";

const atRoot = (cmd: string, args: string[], options: RunOptions = {}) =>
  run(cmd, args, { cwd: ROOT, ...options });

function gofmt() {
  const dirs = atRoot("go", ["list", "-f", "{{.Dir}}", "./..."], { capture: true }).split(/\r?\n/).filter(Boolean);
  const unformatted = atRoot("gofmt", ["-l", ...dirs], { capture: true }).trim();
  if (unformatted) {
    console.error(`這些檔案要執行 gofmt -w：\n${unformatted}`);
    process.exit(1);
  }
}

function golangciLint() {
  const bin = process.env.GOLANGCI_LINT;
  if (bin) atRoot(bin, ["run", "./..."]);
  else atRoot("go", ["tool", "-modfile=tools/go.mod", "golangci-lint", "run", "./..."]);
}

const steps: [string, () => void][] = [
  ["tsc", () => pnpm(["typecheck"])],
  ["comments", () => atRoot(process.execPath, ["scripts/comments.ts"])],
  ["Vitest", () => pnpm(["test"])],
  ["gofmt", gofmt],
  ["golangci-lint", golangciLint],
  ["go vet", () => atRoot("go", ["vet", "./..."])],
  ["go test", () => atRoot("go", ["test", "./..."])],
  ["GOOS=windows go build", () => atRoot("go", ["build", "./..."], { env: { GOOS: "windows" } })],
];

for (const [name, step] of steps) {
  console.log(`\n▶ ${name}`);
  step();
}
console.log("\n✓ pnpm check 全部通過");
