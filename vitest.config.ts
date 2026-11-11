import { configDefaults, defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    projects: [
      "worker/vitest.config.ts",
      "api/vitest.config.ts",
      "web/vitest.config.ts",
      // 檢查 repo 設定檔（例如 wrangler.jsonc）的測試，跑在 Node。
      // 這個 project 從 repo 根目錄比對檔案，所以排除 .claude/worktrees/：worktree 是整個 repo 的副本，放寬 include 時測試會被收兩次。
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
