import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    name: "web",
    environment: "node",
    include: ["src/**/*.test.ts"],
    alias: { "@": `${import.meta.dirname}/src` },
    setupFiles: ["fake-indexeddb/auto"],
    // palette.test.ts 讀 styles.css 的原文比對預設主題；沒列在這裡的 CSS 在測試裡是空的。
    css: { include: [/styles\.css/] },
  },
});
