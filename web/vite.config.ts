import preact from "@preact/preset-vite";
import { defineConfig } from "vite";

export default defineConfig({
  root: import.meta.dirname,
  plugins: [preact()],
  build: { outDir: "dist", emptyOutDir: true },
  // `npm run dev:web` 時把 API 轉給另外開著的 `wrangler dev`。
  server: { proxy: { "/api": "http://localhost:8787" } },
});
