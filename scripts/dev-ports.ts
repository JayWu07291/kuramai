import { createServer } from "node:net";

export const RESET_API_PORTS = range(8797, 10);

function range(start: number, count: number): number[] {
  return Array.from({ length: count }, (_, i) => start + i);
}

function canListen(port: number, host: string): Promise<boolean> {
  return new Promise((resolve) => {
    const server = createServer();
    server.once("error", (err: NodeJS.ErrnoException) => resolve(err.code === "EAFNOSUPPORT" || err.code === "EADDRNOTAVAIL"));
    server.listen({ port, host, exclusive: true }, () => server.close(() => resolve(true)));
  });
}

export async function isFree(port: number): Promise<boolean> {
  for (const host of ["127.0.0.1", "0.0.0.0", "::"]) {
    if (!(await canListen(port, host))) return false;
  }
  return true;
}

export async function firstFreePort(candidates: number[], preferred?: number): Promise<number> {
  const ordered = preferred ? [preferred, ...candidates.filter((p) => p !== preferred)] : candidates;
  for (const port of ordered) {
    if (await isFree(port)) return port;
  }
  throw new Error(`預備的 port 都被占用了：${ordered.join(", ")}`);
}
