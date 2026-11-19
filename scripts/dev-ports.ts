// 本機開發伺服器的 port：每個伺服器有一份預備清單，啟動時依序試，第一個能 listen 的就用，
// 被別的程式占用（例如 Parsec 占著 8787）時自動換下一個。
import { createServer } from "node:net";
import { fileURLToPath } from "node:url";

/** wrangler dev 的 API。 */
export const API_PORTS = range(8787, 10);
/** wrangler dev 的 devtools inspector。 */
export const INSPECTOR_PORTS = range(9229, 10);
/** 重設本機 D1 時暫時啟動的 `cf dev`（scripts/reset-db.ts）：避開開發用的 port，開著的 `pnpm api:dev` 不受影響。 */
export const RESET_API_PORTS = range(8797, 10);
/** Vite（`pnpm dev:web`），避開 Vite 預設的 5173，常被其他專案的 Vite 占用。 */
export const WEB_PORTS = range(5174, 10);

/** `pnpm dev` 實際用的 API port 寫在這裡，Vite 的 /api 代理讀它（web/vite.config.ts）。 */
export const API_PORT_FILE = fileURLToPath(new URL("../.wrangler/dev-api-port", import.meta.url));

function range(start: number, count: number): number[] {
  return Array.from({ length: count }, (_, i) => start + i);
}

/** 在 host 上 listen 得起來：別的程式不管是 listen 還是 bind 了這個 port，都會失敗。 */
function canListen(port: number, host: string): Promise<boolean> {
  return new Promise((resolve) => {
    const server = createServer();
    server.once("error", (err: NodeJS.ErrnoException) => resolve(err.code === "EAFNOSUPPORT" || err.code === "EADDRNOTAVAIL"));
    server.listen({ port, host, exclusive: true }, () => server.close(() => resolve(true)));
  });
}

/** 127.0.0.1、所有 IPv4 和所有 IPv6 位址都沒人用（沒有 IPv6 的機器略過 IPv6）。 */
export async function isFree(port: number): Promise<boolean> {
  for (const host of ["127.0.0.1", "0.0.0.0", "::"]) {
    if (!(await canListen(port, host))) return false;
  }
  return true;
}

/** 清單裡第一個可用的 port；preferred（例如預覽工具給的 PORT）可用時優先。 */
export async function firstFreePort(candidates: number[], preferred?: number): Promise<number> {
  const ordered = preferred ? [preferred, ...candidates.filter((p) => p !== preferred)] : candidates;
  for (const port of ordered) {
    if (await isFree(port)) return port;
  }
  throw new Error(`預備的 port 都被占用了：${ordered.join(", ")}`);
}
