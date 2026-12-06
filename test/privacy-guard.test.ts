import { spawnSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import type { Environments } from "../api/environments.ts";
import { forbiddenTrackedFiles, localSecretsFrom, scanRepo, textProblems } from "../scripts/privacy-guard.ts";

function importsFrom(file: string, seen = new Set<string>()): string[] {
  if (seen.has(file)) return [];
  seen.add(file);
  const specifiers = [...readFileSync(file, "utf8").matchAll(/^import [^;]*? from "([^"]+)";/gm)].map((m) => m[1]);
  return specifiers.flatMap((s) => (s.startsWith(".") ? importsFrom(join(dirname(file), s), seen) : [s]));
}

describe("CI 在 pnpm install 前執行 privacy-guard.ts", () => {
  it("privacy-guard.ts 和它 import 的模組只用 node 內建模組", () => {
    expect(importsFrom("scripts/privacy-guard.ts").filter((s) => !s.startsWith("node:"))).toEqual([]);
  });
});

describe("禁止追蹤私密檔案", () => {
  it("擋下私密設定檔與金鑰檔，忽略 .claude/worktrees/ 與範例檔", () => {
    const problems = forbiddenTrackedFiles([
      "api/.dev.vars",
      "api/.reset.vars",
      "api/.reset.op.env",
      "api/.environments.local.json",
      ".env.local",
      "cert/app.p12",
      "cert/dev.mobileprovision",
      "api/environments.example.json",
      ".claude/worktrees/x/api/.dev.vars",
    ]);
    expect(problems.map((p) => p.file)).toEqual([
      "api/.dev.vars",
      "api/.reset.vars",
      "api/.reset.op.env",
      "api/.environments.local.json",
      ".env.local",
      "cert/app.p12",
      "cert/dev.mobileprovision",
    ]);
  });
});

describe("內容結構規則", () => {
  it("擋下真實 workers.dev、r2.dev 與 cloudflareaccess.com 網址，放行範例與測試佔位符", () => {
    expect(textProblems("a.ts", 'const u = "https://kuramai.my-sub.workers.dev";')).toHaveLength(1);
    expect(textProblems("a.md", "https://pub-0123456789abcdef0123456789abcdef.r2.dev/ios/source.json")).toHaveLength(1);
    expect(textProblems("a.ts", 'const t = "my-private-team.cloudflareaccess.com";')).toHaveLength(1);

    expect(textProblems("a.json", '{"url": "https://kuramai.example.workers.dev"}')).toEqual([]);
    expect(textProblems("a.json", '{"accessTeamDomain": "team.cloudflareaccess.com"}')).toEqual([]);
    expect(textProblems("api/vitest.config.ts", 'ACCESS_TEAM_DOMAIN: "kuramai-test.cloudflareaccess.com"')).toEqual([]);
  });

  it("擋下個人 Email 與本機路徑，放行 noreply 與佔位符", () => {
    expect(textProblems("a.md", "聯絡 alice123@gmail.com")).toHaveLength(1);
    expect(textProblems("a.md", "檔案在 C:\\Users\\someone\\Desktop\\a.txt")).toHaveLength(1);
    expect(textProblems("a.md", "目錄 E:\\LedgerData\\backup")).toHaveLength(1);
    expect(textProblems("a.sh", "base=/home/gh-runner")).toHaveLength(1);

    expect(textProblems("a.md", "作者 97496347+JayWu07291@users.noreply.github.com")).toEqual([]);
    expect(textProblems("a.md", "範例 user@gmail.com 與 me@example.com")).toEqual([]);
    expect(textProblems("a.md", "路徑 C:\\Users\\<user>\\app")).toEqual([]);
  });

  it("擋下私鑰、權杖與 1Password op:// 參照", () => {
    expect(textProblems("a.env", "ACCESS_CLIENT_ID=op://Private/item/id")).toHaveLength(1);
    expect(textProblems("a.pem", "-----BEGIN PRIVATE KEY-----")).toHaveLength(1);
    expect(textProblems("a.ts", 'const t = "ghp_1234567890abcdefghij123456";')).toHaveLength(1);
  });

  it("workflow 擋下 self-hosted runner 與 vars 中的雲端識別碼", () => {
    expect(textProblems(".github/workflows/ci.yml", "    runs-on: [self-hosted, custom]")).toHaveLength(1);
    expect(textProblems(".github/workflows/ios.yml", "ACCOUNT_ID: ${{ vars.CLOUDFLARE_ACCOUNT_ID }}")).toHaveLength(1);
    expect(textProblems(".github/workflows/ios.yml", "PUBLIC_URL: ${{ vars.R2_PUBLIC_URL }}")).toHaveLength(1);

    expect(textProblems(".github/workflows/ci.yml", "    runs-on: ubuntu-latest")).toEqual([]);
    expect(textProblems(".github/workflows/ios.yml", "ACCOUNT_ID: ${{ secrets.CLOUDFLARE_ACCOUNT_ID }}")).toEqual([]);
  });
});

describe("動態本機環境黑名單", () => {
  const envs: Environments = {
    kuramai: {
      url: "https://kuramai.secret-sub.workers.dev",
      d1Id: "11111111-2222-4333-8444-555555555555",
      accessTeamDomain: "secret-team.cloudflareaccess.com",
    },
    "kuramai-test": {
      url: "https://kuramai-test.secret-sub.workers.dev",
      d1Id: "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee",
      accessTeamDomain: "secret-team.cloudflareaccess.com",
    },
  };

  it("比對出本機設定的實際 D1 ID、無連字號寫法與前綴，且不把實際值印進錯誤訊息", () => {
    const secrets = localSecretsFrom(envs);
    const problems = scanRepo(
      ["docs/note.md", "api/x.ts"],
      (f) => (f === "docs/note.md" ? "id: 11111111222243338444555555555555" : 'const s = "secret-team";'),
      envs,
    );
    expect(problems).toHaveLength(2);
    expect(secrets.length).toBeGreaterThan(0);
    for (const p of problems) {
      expect(p.rule).not.toContain("11111111");
      expect(p.rule).not.toContain("secret-team");
    }
  });
});

describe("--stdin 模式", () => {
  const script = fileURLToPath(new URL("../scripts/privacy-guard.ts", import.meta.url));

  it("乾淨的 PR 文字回 0，含敏感路徑的 PR 文字回 1", () => {
    const ok = spawnSync(process.execPath, [script, "--stdin", "PR"], { input: "feat: 一般更新\n", encoding: "utf8" });
    expect(ok.status).toBe(0);

    const bad = spawnSync(process.execPath, [script, "--stdin", "PR"], {
      input: "fix: 備份目錄在 E:\\LedgerData\\a.json\n",
      encoding: "utf8",
    });
    expect(bad.status).toBe(1);
    expect(bad.stderr).toContain("PR:1");
  });
});
