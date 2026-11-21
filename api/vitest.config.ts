import { execFileSync } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { cloudflareTest, readD1Migrations } from "@cloudflare/vitest-plugin";
import { defineConfig } from "vitest/config";

const dir = import.meta.dirname;

function blankLocalVars(): Record<string, string> {
  const names = [".dev.vars", ".env", ".env.local"]
    .map((file) => path.join(dir, file))
    .filter(existsSync)
    .flatMap((file) => [...readFileSync(file, "utf8").matchAll(/^\s*(?:export\s+)?([A-Za-z_]\w*)\s*=/gm)].map((m) => m[1]));
  return Object.fromEntries(names.map((name) => [name, ""]));
}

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
