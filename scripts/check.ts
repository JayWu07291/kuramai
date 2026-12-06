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

type Step = [name: string, step: () => void];

const groups: Record<string, Step[]> = {
  ts: [
    ["tsc", () => pnpm(["typecheck"])],
    ["comments", () => atRoot(process.execPath, ["scripts/comments.ts"])],
    ["avoid words", () => atRoot(process.execPath, ["scripts/avoid-words.ts"])],
    ["doc sizes", () => atRoot(process.execPath, ["scripts/doc-sizes.ts"])],
    ["privacy", () => atRoot(process.execPath, ["scripts/privacy-guard.ts"])],
    ["Vitest", () => pnpm(["test"])],
  ],
  go: [
    ["gofmt", gofmt],
    ["golangci-lint", golangciLint],
    ["actionlint", () => atRoot("go", ["tool", "-modfile=tools/go.mod", "actionlint"])],
    ["layout tests", () => atRoot("go", ["run", "./cmd/layoutcheck"])],
    ["go vet", () => atRoot("go", ["vet", "./..."])],
    ["go test", () => atRoot("go", ["test", "./..."])],
    ["GOOS=windows go build", () => atRoot("go", ["build", "./..."], { env: { GOOS: "windows" } })],
  ],
};

export function stepsFor(group?: string): Step[] {
  if (group === undefined) return Object.values(groups).flat();
  if (!Object.hasOwn(groups, group)) throw new Error(`不認得的群組 ${group}，可用的群組：${Object.keys(groups).join("、")}`);
  return groups[group];
}

if (import.meta.main) {
  const group = process.argv[2];
  let steps: Step[];
  try {
    steps = stepsFor(group);
  } catch (err) {
    console.error(err instanceof Error ? err.message : String(err));
    process.exit(1);
  }
  for (const [name, step] of steps) {
    console.log(`\n▶ ${name}`);
    step();
  }
  console.log(`\n✓ pnpm check${group ? ` ${group}` : ""} 全部通過`);
}
