import { spawnSync } from "node:child_process";
import { copyFileSync, mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { beforeAll, describe, expect, it } from "vitest";
import { ROOT } from "../scripts/run.ts";

const IMPURE = 'import (\n\t"database/sql"\n\t"net/http"\n\t"os"\n\t"time"\n)\n\nvar _ = sql.ErrNoRows\nvar _ = http.MethodGet\nvar _ = os.Getenv\nvar _ = time.Since\n\nfunc Now() time.Time {\n\treturn time.Now()\n}\n';

const APP_BANNED =
  'package main\n\ntype mygoPkg struct{}\nfunc (mygoPkg) NewTabs() {}\nvar mygo mygoPkg\n\ntype uiPkg struct{}\nfunc (uiPkg) AlertDialog() {}\nvar ui uiPkg\n\ntype appHost struct{}\nfunc (appHost) OnDidBecomeActive() {}\n\nfunc Bad(h appHost) {\n\th.OnDidBecomeActive()\n\tmygo.NewTabs()\n\tui.AlertDialog()\n}\n';

const FILES: Record<string, string> = {
  "go.mod": "module example.com/lint\n\ngo 1.27\n",
  "rules/impure.go": `package rules\n\n${IMPURE}`,
  "rules/pure.go": "package rules\n\nimport \"time\"\n\nfunc Day(t time.Time) time.Time {\n\treturn t.Truncate(24 * time.Hour)\n}\n",
  "rules/impure_test.go": `package rules\n\n${IMPURE.replace("func Now", "func testNow")}\nvar _ = testNow\n`,
  "screen/impure.go": `package screen\n\n${IMPURE}`,
  "app/ios/banned.go": APP_BANNED,
  "app/ios/banned_test.go": 'package main\n\nfunc testBad(h appHost) {\n\th.OnDidBecomeActive()\n\tmygo.NewTabs()\n\tui.AlertDialog()\n}\n\nvar _ = testBad\n',
};

let found: string[];

beforeAll(() => {
  const root = mkdtempSync(join(tmpdir(), "golangci-"));
  for (const [path, source] of Object.entries(FILES)) {
    mkdirSync(dirname(join(root, path)), { recursive: true });
    writeFileSync(join(root, path), source);
  }
  copyFileSync(join(ROOT, ".golangci.yml"), join(root, ".golangci.yml"));
  const result = spawnSync("go", ["tool", `-modfile=${join(ROOT, "tools/go.mod")}`, "golangci-lint", "run", "--allow-parallel-runners", "--output.text.path=stdout", "./..."], {
    cwd: root,
    encoding: "utf8",
  });
  found = result.stdout
    .split(/\r?\n/)
    .map((line) => /^([\w/\\.]+):\d+:\d+: .*\((\w+)\)$/.exec(line))
    .filter((m) => m !== null)
    .map((m) => `${m[1].replaceAll("\\", "/")} ${m[2]}`)
    .sort();
}, 300_000);

describe("rules/ 的非測試檔是純函式", () => {
  it("擋下 time.Now、time.Since、os、net/http 和 database/sql", () => {
    expect(found.filter((f) => f.startsWith("rules/impure.go"))).toEqual([
      "rules/impure.go depguard",
      "rules/impure.go depguard",
      "rules/impure.go depguard",
      "rules/impure.go forbidigo",
      "rules/impure.go forbidigo",
    ]);
  });

  it("時間從參數傳進來時通過", () => {
    expect(found.filter((f) => f.startsWith("rules/pure.go"))).toEqual([]);
  });

  it("rules/ 的測試檔和其他套件不檢查純函式規則", () => {
    expect(found.filter((f) => !f.startsWith("rules/impure.go") && !f.startsWith("app/ios/banned.go"))).toEqual([]);
  });

  it("app/ 擋下 OnDidBecomeActive、mygo.NewTabs 和 ui.AlertDialog", () => {
    expect(found.filter((f) => f.startsWith("app/ios/banned.go"))).toEqual([
      "app/ios/banned.go forbidigo",
      "app/ios/banned.go forbidigo",
      "app/ios/banned.go forbidigo",
    ]);
  });
});
