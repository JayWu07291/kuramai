import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "./App";
import { startPalette } from "./palette-store";
import "./styles.css";

startPalette();
// 瀏覽器檢查用的 window.__ledgerCheck()（docs/agents/browser-verification.md），正式版不打包。
if (import.meta.env.DEV) void import("./dev-check").then((m) => m.install());

createRoot(document.getElementById("app")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
