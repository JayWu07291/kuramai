import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { readFileSync } from "node:fs";
import { defineConfig } from "vite";
import { VitePWA } from "vite-plugin-pwa";
import { API_PORT_FILE, API_PORTS, firstFreePort, isFree, WEB_PORTS } from "../scripts/dev-ports.ts";

async function apiPort(): Promise<number> {
  let port = Number(process.env.LEDGER_API_PORT) || API_PORTS[0];
  if (!process.env.LEDGER_API_PORT) {
    try {
      port = Number(readFileSync(API_PORT_FILE, "utf8"));
    } catch {}
  }
  if (await isFree(port)) console.warn(`port ${port} 上沒有 API，請先開 pnpm dev，再重開 pnpm dev:web`);
  return port;
}

export default defineConfig(async ({ command }) => ({
  root: import.meta.dirname,
  plugins: [
    react(),
    tailwindcss(),
    VitePWA({
      registerType: "autoUpdate",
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
        navigateFallbackDenylist: [/^\/api\//],
      },
    }),
  ],
  resolve: { alias: { "@": `${import.meta.dirname}/src` } },
  build: { outDir: "dist", emptyOutDir: true },
  server:
    command === "serve"
      ? {
          port: await firstFreePort(WEB_PORTS, Number(process.env.PORT) || undefined),
          strictPort: true,
          proxy: { "/api": `http://localhost:${await apiPort()}` },
        }
      : undefined,
}));
