import { existsSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { createServer, type Server } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, describe, expect, it } from "vitest";
import { firstFreePort, isFree, releasePortFile } from "../scripts/dev-ports.ts";

const servers: Server[] = [];
afterEach(async () => {
  await Promise.all(servers.splice(0).map((s) => new Promise((resolve) => s.close(resolve))));
});

async function occupy(host: string, port = 0): Promise<number> {
  const server = createServer();
  servers.push(server);
  await new Promise<void>((resolve) => server.listen({ port, host }, resolve));
  return (server.address() as { port: number }).port;
}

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

describe("結束時清掉 port 檔", () => {
  const dirs: string[] = [];
  afterEach(() => {
    for (const dir of dirs.splice(0)) rmSync(dir, { recursive: true, force: true });
  });

  function scratch(): string {
    const dir = mkdtempSync(join(tmpdir(), "dev-port-"));
    dirs.push(dir);
    return dir;
  }

  it("檔案寫的是自己的 port 時刪掉", () => {
    const file = join(scratch(), "dev-api-port");
    writeFileSync(file, "8787");

    releasePortFile(file, 8787);

    expect(existsSync(file)).toBe(false);
  });

  it("檔案寫的是別人的 port 時留著", () => {
    const file = join(scratch(), "dev-api-port");
    writeFileSync(file, "8788");

    releasePortFile(file, 8787);

    expect(existsSync(file)).toBe(true);
  });

  it("檔案已經不在時不算錯", () => {
    expect(() => releasePortFile(join(scratch(), "dev-api-port"), 8787)).not.toThrow();
  });

  it("其他錯誤丟出來", () => {
    expect(() => releasePortFile(scratch(), 8787)).toThrow(/EISDIR/);
  });
});
