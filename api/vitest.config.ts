import { execFileSync } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { cloudflareTest, readD1Migrations } from "@cloudflare/vitest-plugin";
import { defineConfig } from "vitest/config";

const dir = import.meta.dirname;

/**
 * 本機的 `api/.dev.vars`（例如 `ACCESS_DEV_BYPASS`）會被讀進測試，plugin 沒有選項關掉。
 * 把裡面出現的變數全部蓋成空字串，測試結果才不會跟著各人本機的檔案變。
 */
function blankLocalVars(): Record<string, string> {
  const names = [".dev.vars", ".env", ".env.local"]
    .map((file) => path.join(dir, file))
    .filter(existsSync)
    .flatMap((file) => [...readFileSync(file, "utf8").matchAll(/^\s*(?:export\s+)?([A-Za-z_]\w*)\s*=/gm)].map((m) => m[1]));
  return Object.fromEntries(names.map((name) => [name, ""]));
}

/**
 * 種子資料的送出（#208）：執行 `go run ./cmd/seed`，交給 test/seed.test.ts 依序送進 Worker。
 * 測試在 workerd 中跑，不能執行指令，所以在這裡（Node）產生，用 provide 傳進去。「今天」固定，結果不跟著日期變。
 */
function seedCommits(): string {
  const out = mkdtempSync(path.join(tmpdir(), "kuramai-seed-"));
  try {
    const file = path.join(out, "seed.json");
    execFileSync("go", ["run", "./cmd/seed", "-out", file, "-today", "2026-11-12"], { cwd: path.join(dir, ".."), stdio: ["ignore", "ignore", "inherit"] });
    return readFileSync(file, "utf8");
  } finally {
    rmSync(out, { recursive: true, force: true });
  }
}

export default defineConfig({
  plugins: [
    cloudflareTest(async () => ({
      experimental: { newConfig: { configPath: path.join(dir, "cloudflare.config.ts") } },
      miniflare: {
        bindings: {
          ...blankLocalVars(),
          // 接縫 2 用正式的 migration（#149 Testing Decisions）。
          TEST_MIGRATIONS: await readD1Migrations(path.join(dir, "migrations")),
          ACCESS_TEAM_DOMAIN: "kuramai-test.cloudflareaccess.com",
          ACCESS_AUD: "test-aud",
          ACCESS_ALLOWED_EMAILS: "me@example.com",
          ACCESS_SERVICE_CLIENT_ID: "seed-client.access",
        },
      },
    })),
  ],
  test: {
    name: "api",
    include: ["test/**/*.test.ts"],
    setupFiles: ["test/apply-migrations.ts", "test/fake-access.ts"],
    provide: { seedCommits: seedCommits() },
  },
});
