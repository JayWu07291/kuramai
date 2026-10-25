// `npm run dev`：套用本機 D1 的 migration，再用預備清單裡可用的 port 啟動 wrangler dev（scripts/dev-ports.ts）。
// 額外的參數照樣交給 wrangler dev，例如另開一份資料：`npm run dev -- --persist-to .wrangler/state-b`。
import { spawn, spawnSync } from "node:child_process";
import { mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { dirname } from "node:path";
import { fileURLToPath } from "node:url";
import { API_PORT_FILE, API_PORTS, firstFreePort, INSPECTOR_PORTS } from "./dev-ports.ts";

const wrangler = fileURLToPath(new URL("../node_modules/wrangler/bin/wrangler.js", import.meta.url));
const extra = process.argv.slice(2);
// migration 要套用到 wrangler dev 用的那份資料。
const persistAt = extra.indexOf("--persist-to");
const persist = persistAt >= 0 ? extra.slice(persistAt, persistAt + 2) : [];

const migrated = spawnSync(process.execPath, [wrangler, "d1", "migrations", "apply", "ledger", "--local", ...persist], {
  stdio: "inherit",
});
if (migrated.status !== 0) process.exit(migrated.status ?? 1);

// 預覽工具會用 PORT 指定 port；被占用時一樣換清單裡的下一個。
const port = await firstFreePort(API_PORTS, Number(process.env.PORT) || undefined);
const inspector = await firstFreePort(INSPECTOR_PORTS);
mkdirSync(dirname(API_PORT_FILE), { recursive: true });
writeFileSync(API_PORT_FILE, String(port));
console.log(`API：http://localhost:${port}（inspector ${inspector}）`);

const child = spawn(process.execPath, [wrangler, "dev", "--port", String(port), "--inspector-port", String(inspector), ...extra], {
  stdio: "inherit",
});

/** 結束時清掉 port 檔，除非後來另一個 `npm run dev` 已經改寫成它的 port。 */
function cleanUp() {
  try {
    if (readFileSync(API_PORT_FILE, "utf8") === String(port)) rmSync(API_PORT_FILE);
  } catch {
    // 檔案已經不在了。
  }
}

for (const signal of ["SIGINT", "SIGTERM"] as const) process.on(signal, () => child.kill(signal));
child.on("exit", (code) => {
  cleanUp();
  process.exit(code ?? 0);
});
