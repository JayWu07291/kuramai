import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    name: "web",
    environment: "node",
    include: ["src/**/*.test.ts"],
    alias: { "@": `${import.meta.dirname}/src` },
    setupFiles: ["fake-indexeddb/auto"],
    css: { include: [/styles\.css/] },
  },
});
