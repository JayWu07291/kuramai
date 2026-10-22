import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

export default defineConfig({
  root: import.meta.dirname,
  plugins: [react()],
  build: { outDir: "dist", emptyOutDir: true },
  // `npm run dev:web` 時把 API 轉給另外開著的 `wrangler dev`。
  server: { proxy: { "/api": "http://localhost:8787" } },
});
