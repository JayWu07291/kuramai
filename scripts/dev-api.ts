import { spawn, spawnSync } from "node:child_process";
import { mkdirSync, writeFileSync } from "node:fs";
import { dirname } from "node:path";
import { fileURLToPath } from "node:url";
import { API_PORT_FILE, API_PORTS, firstFreePort, INSPECTOR_PORTS, releasePortFile } from "./dev-ports.ts";

const wrangler = fileURLToPath(new URL("../node_modules/wrangler/bin/wrangler.js", import.meta.url));
const extra = process.argv.slice(2);
const persistAt = extra.indexOf("--persist-to");
const persist = persistAt >= 0 ? extra.slice(persistAt, persistAt + 2) : [];

const migrated = spawnSync(process.execPath, [wrangler, "d1", "migrations", "apply", "ledger", "--local", ...persist], {
  stdio: "inherit",
});
if (migrated.status !== 0) process.exit(migrated.status ?? 1);

const port = await firstFreePort(API_PORTS, Number(process.env.PORT) || undefined);
const inspector = await firstFreePort(INSPECTOR_PORTS);
mkdirSync(dirname(API_PORT_FILE), { recursive: true });
writeFileSync(API_PORT_FILE, String(port));
console.log(`API：http://localhost:${port}（inspector ${inspector}）`);

const child = spawn(process.execPath, [wrangler, "dev", "--port", String(port), "--inspector-port", String(inspector), ...extra], {
  stdio: "inherit",
});

function cleanUp() {
  try {
    releasePortFile(API_PORT_FILE, port);
  } catch (err) {
    console.error(`刪不掉 ${API_PORT_FILE}，Vite 的 /api 代理可能會連到舊的 port：`, err);
  }
}

for (const signal of ["SIGINT", "SIGTERM"] as const) process.on(signal, () => child.kill(signal));
child.on("exit", (code) => {
  cleanUp();
  process.exit(code ?? 0);
});
