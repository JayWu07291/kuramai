import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    projects: [
      "worker/vitest.config.ts",
      "web/vitest.config.ts",
      // 檢查 repo 設定檔（例如 wrangler.jsonc）的測試，跑在 Node。
      { test: { name: "repo", environment: "node", include: ["test/**/*.test.ts"] } },
    ],
  },
});
