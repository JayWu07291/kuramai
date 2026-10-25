import path from "node:path";
import { cloudflareTest, readD1Migrations } from "@cloudflare/vitest-plugin";
import { defineConfig } from "vitest/config";

const root = path.resolve(import.meta.dirname, "..");

export default defineConfig({
  plugins: [
    cloudflareTest(async () => ({
      wrangler: { configPath: path.join(root, "wrangler.jsonc") },
      miniflare: {
        bindings: {
          TEST_MIGRATIONS: await readD1Migrations(path.join(import.meta.dirname, "migrations")),
          ACCESS_TEAM_DOMAIN: "ledger-test.cloudflareaccess.com",
          ACCESS_AUD: "test-aud",
          ACCESS_ALLOWED_EMAILS: "me@example.com, partner@example.com",
          // wrangler 會讀開發者本機的 .dev.vars；測試固定關掉繞過，不受它影響。
          ACCESS_DEV_BYPASS: "",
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
