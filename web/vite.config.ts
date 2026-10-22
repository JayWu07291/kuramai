import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";
import { VitePWA } from "vite-plugin-pwa";

export default defineConfig({
  root: import.meta.dirname,
  plugins: [
    react(),
    tailwindcss(),
    // service worker 快取 App 外殼，離線也打得開；資料的快取在 IndexedDB（src/sync）。
    VitePWA({
      registerType: "autoUpdate",
      // 整個網站在 Cloudflare Access 後面，抓 manifest 要帶 cookie。
      useCredentials: true,
      includeAssets: ["favicon.png", "apple-touch-icon-180x180.png"],
      manifest: {
        name: "Ledger 記帳",
        short_name: "Ledger",
        lang: "zh-Hant",
        start_url: "/",
        scope: "/",
        display: "standalone",
        background_color: "#f7f3ec",
        theme_color: "#f7f3ec",
        icons: [
          { src: "pwa-192x192.png", sizes: "192x192", type: "image/png" },
          { src: "pwa-512x512.png", sizes: "512x512", type: "image/png" },
          { src: "maskable-icon-512x512.png", sizes: "512x512", type: "image/png", purpose: "maskable" },
        ],
      },
      workbox: {
        navigateFallback: "/index.html",
        // API 一律走網路；離線時由同步模組的 outbox 和快取接手。
        navigateFallbackDenylist: [/^\/api\//],
      },
    }),
  ],
  resolve: { alias: { "@": `${import.meta.dirname}/src` } },
  build: { outDir: "dist", emptyOutDir: true },
  // `npm run dev:web` 時把 API 轉給另外開著的 `wrangler dev`。
  server: { proxy: { "/api": "http://localhost:8787" } },
});
