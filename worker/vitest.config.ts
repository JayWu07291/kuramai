import { existsSync, readFileSync } from "node:fs";
import path from "node:path";
import { cloudflareTest, readD1Migrations } from "@cloudflare/vitest-plugin";
import { defineConfig } from "vitest/config";

const root = path.resolve(import.meta.dirname, "..");

/**
 * wrangler 會讀開發者本機的 .dev.vars（沒有的話讀 .env），plugin 沒有選項關掉。
 * 把裡面出現的變數全部蓋成空字串，測試結果才不會跟著各人本機的檔案變。
 */
function blankLocalVars(): Record<string, string> {
  const names = [".dev.vars", ".env", ".env.local"]
    .map((file) => path.join(root, file))
    .filter(existsSync)
    .flatMap((file) => [...readFileSync(file, "utf8").matchAll(/^\s*(?:export\s+)?([A-Za-z_]\w*)\s*=/gm)].map((m) => m[1]));
  return Object.fromEntries(names.map((name) => [name, ""]));
}

export default defineConfig({
  plugins: [
    cloudflareTest(async () => ({
      wrangler: { configPath: path.join(root, "wrangler.jsonc") },
      miniflare: {
        bindings: {
          ...blankLocalVars(),
          TEST_MIGRATIONS: await readD1Migrations(path.join(import.meta.dirname, "migrations")),
          ACCESS_TEAM_DOMAIN: "ledger-test.cloudflareaccess.com",
          ACCESS_AUD: "test-aud",
          ACCESS_ALLOWED_EMAILS: "me@example.com, partner@example.com",
        },
      },
    })),
  ],
  test: {
    name: "worker",
    include: ["test/**/*.test.ts"],
    setupFiles: ["test/apply-migrations.ts", "test/fake-access.ts"],
  },
});
