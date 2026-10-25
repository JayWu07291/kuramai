import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { readFileSync } from "node:fs";
import { defineConfig } from "vite";
import { VitePWA } from "vite-plugin-pwa";
import { API_PORT_FILE, API_PORTS, firstFreePort, isFree, WEB_PORTS } from "../scripts/dev-ports.ts";

/**
 * `npm run dev` 寫下的 API port；LEDGER_API_PORT 可以指定別的，都沒有時用清單第一個。
 * 預覽工具直接結束程序時 port 檔會留著，所以檢查那個 port 真的有人在聽。
 */
async function apiPort(): Promise<number> {
  let port = Number(process.env.LEDGER_API_PORT) || API_PORTS[0];
  if (!process.env.LEDGER_API_PORT) {
    try {
      port = Number(readFileSync(API_PORT_FILE, "utf8"));
    } catch {
      // 還沒開過 npm run dev。
    }
  }
  if (await isFree(port)) console.warn(`port ${port} 上沒有 API，請先開 npm run dev，再重開 npm run dev:web`);
  return port;
}

export default defineConfig(async ({ command }) => ({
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
  // `npm run dev:web`：Vite 用預備清單裡可用的 port（預覽工具給的 PORT 優先），API 轉給另外開著的 `wrangler dev`。
  server:
    command === "serve"
      ? {
          port: await firstFreePort(WEB_PORTS, Number(process.env.PORT) || undefined),
          strictPort: true,
          proxy: { "/api": `http://localhost:${await apiPort()}` },
        }
      : undefined,
}));
