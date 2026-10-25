import { createServer, type Server } from "node:net";
import { afterEach, describe, expect, it } from "vitest";
import { firstFreePort, isFree } from "../scripts/dev-ports.ts";

const servers: Server[] = [];
afterEach(async () => {
  await Promise.all(servers.splice(0).map((s) => new Promise((resolve) => s.close(resolve))));
});

/** 模擬別的程式占著 port：系統給一個空的 port，在 host 上 listen 住。 */
async function occupy(host: string, port = 0): Promise<number> {
  const server = createServer();
  servers.push(server);
  await new Promise<void>((resolve) => server.listen({ port, host }, resolve));
  return (server.address() as { port: number }).port;
}

/** 系統給的一個空 port，馬上放掉。 */
async function spare(): Promise<number> {
  const port = await occupy("127.0.0.1");
  await new Promise((resolve) => servers.pop()?.close(resolve));
  return port;
}

describe("本機開發伺服器的 port", () => {
  it.each(["127.0.0.1", "0.0.0.0"])("別的程式在 %s 占著的 port 不能用", async (host) => {
    expect(await isFree(await occupy(host))).toBe(false);
  });

  it("清單第一個被占用時換下一個", async () => {
    const taken = await occupy("0.0.0.0");
    const next = await spare();

    expect(await firstFreePort([taken, next])).toBe(next);
  });

  it("指定的 port 可用時優先，被占用時照清單", async () => {
    const taken = await occupy("127.0.0.1");
    const [free, preferred] = [await spare(), await spare()];

    expect(await firstFreePort([free], preferred)).toBe(preferred);
    expect(await firstFreePort([free], taken)).toBe(free);
  });

  it("全部被占用時說出試過哪些", async () => {
    const taken = await occupy("0.0.0.0");

    await expect(firstFreePort([taken])).rejects.toThrow(String(taken));
  });
});
