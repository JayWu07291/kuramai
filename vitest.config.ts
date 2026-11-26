import { configDefaults, defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    projects: [
      "api/vitest.config.ts",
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
