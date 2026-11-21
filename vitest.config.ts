import { configDefaults, defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    projects: [
      "worker/vitest.config.ts",
      "api/vitest.config.ts",
      "web/vitest.config.ts",
      {
        test: {
          name: "repo",
          environment: "node",
          include: ["test/**/*.test.ts", ".claude/hooks/**/*.test.ts"],
          exclude: [...configDefaults.exclude, ".claude/worktrees/**"],
        },
      },
    ],
  },
});
