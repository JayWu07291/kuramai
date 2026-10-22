import { describe, expect, it } from "vitest";
import type { NewTransaction } from "../../../worker/src/transactions";
import { type Change, createSync, type SyncOptions } from "./sync";

const change = (id: string): Change => ({
  type: "create",
  id,
  body: {
    id,
    kind: "expense",
    date: "2026-10-22",
    item: "午餐",
    note: null,
    categoryId: 1,
    amount: 87,
    paymentAccountId: 1,
    paymentMethod: "cash",
    tagIds: [],
    source: "mobile",
  } as NewTransaction,
});

/** 跟真的 API 一樣用 UUID 去重：同一個 id 送第二次不會多一筆。 */
function fakeApi() {
  const stored = new Map<string, NewTransaction>();
  const attempts: string[] = [];
  /** 依序消耗：每次送出先拿掉第一個，"network" 是網路錯誤，數字是 HTTP 狀態碼，"lost" 是伺服器收到了但回應沒有回來。 */
  const failures: ("network" | "lost" | number)[] = [];
  const send = async ({ body }: Change) => {
    attempts.push(body.id);
    const failure = failures.shift();
    if (failure === "network") throw new TypeError("Failed to fetch");
    if (typeof failure === "number") throw Object.assign(new Error(`HTTP ${failure}`), { status: failure });
    if (!stored.has(body.id)) stored.set(body.id, body);
    if (failure === "lost") throw new TypeError("Failed to fetch");
  };
  return { stored, attempts, failures, send };
}

const dbName = () => `ledger-${crypto.randomUUID()}`;
/** 離線：每次都網路錯誤，退避等待也不會結束。 */
const offline: Pick<SyncOptions, "send" | "wait"> = {
  send: async () => {
    throw new TypeError("Failed to fetch");
  },
  wait: () => new Promise(() => {}),
};

describe("同步模組", () => {
  it("離線時排入的變更寫進 outbox，重新整理後仍然在，待送數量正確", async () => {
    const name = dbName();
    const first = createSync({ name, ...offline });
    await first.enqueue(change("a"));
    await first.enqueue(change("b"));
    expect(await first.pendingCount()).toBe(2);
    first.close();

    const reopened = createSync({ name, ...offline });

    expect(await reopened.pendingCount()).toBe(2);
    expect((await reopened.pending()).map((c) => c.id)).toEqual(["a", "b"]);
    reopened.close();
  });

  it("重新連線後依序送出，送出成功就從 outbox 移除", async () => {
    const name = dbName();
    const offlineSync = createSync({ name, ...offline });
    for (const id of ["a", "b", "c"]) await offlineSync.enqueue(change(id));
    offlineSync.close();

    const api = fakeApi();
    const sync = createSync({ name, send: api.send, wait: async () => {} });
    await sync.flush();

    expect([...api.stored.keys()]).toEqual(["a", "b", "c"]);
    expect(await sync.pendingCount()).toBe(0);
    sync.close();
  });

  it("網路錯誤和 5xx 用指數退避重試，重送沿用同一個 UUID，伺服器不會多一筆", async () => {
    const api = fakeApi();
    api.failures.push("lost", 503, "network");
    const waits: number[] = [];
    const sync = createSync({ name: dbName(), send: api.send, wait: async (ms) => void waits.push(ms) });

    await sync.enqueue(change("a"));
    await sync.flush();

    expect(api.attempts).toEqual(["a", "a", "a", "a"]);
    expect(api.stored.size).toBe(1);
    expect(waits).toEqual([1000, 2000, 4000]);
    expect(await sync.pendingCount()).toBe(0);
    sync.close();
  });

  it("退避時間最多一分鐘", async () => {
    const api = fakeApi();
    api.failures.push(...Array(10).fill(500));
    const waits: number[] = [];
    const sync = createSync({ name: dbName(), send: api.send, wait: async (ms) => void waits.push(ms) });

    await sync.enqueue(change("a"));
    await sync.flush();

    expect(waits.at(-1)).toBe(60_000);
    sync.close();
  });

  it.each([401, 403, 408, 429])("%i 是暫時的（例如 Cloudflare Access 登入過期），保留在 outbox 繼續重試", async (status) => {
    const api = fakeApi();
    api.failures.push(status);
    const rejected: string[] = [];
    const sync = createSync({ name: dbName(), send: api.send, wait: async () => {}, onRejected: (c) => rejected.push(c.id) });

    await sync.enqueue(change("a"));
    await sync.flush();

    expect(rejected).toEqual([]);
    expect(api.attempts).toEqual(["a", "a"]);
    expect([...api.stored.keys()]).toEqual(["a"]);
    sync.close();
  });

  it("4xx 重送也不會成功，從 outbox 移除並回報，不擋住後面的變更", async () => {
    const api = fakeApi();
    api.failures.push(400);
    const rejected: string[] = [];
    const sync = createSync({
      name: dbName(),
      send: api.send,
      wait: async () => {},
      onRejected: (c) => rejected.push(c.id),
    });

    await sync.enqueue(change("a"));
    await sync.enqueue(change("b"));
    await sync.flush();

    expect(rejected).toEqual(["a"]);
    expect([...api.stored.keys()]).toEqual(["b"]);
    expect(await sync.pendingCount()).toBe(0);
    sync.close();
  });

  it("排入時自動送出，送完通知訂閱者", async () => {
    const api = fakeApi();
    const sync = createSync({ name: dbName(), send: api.send, wait: async () => {} });
    const drained = new Promise<void>((resolve) => {
      sync.subscribe(async () => {
        if ((await sync.pendingCount()) === 0) resolve();
      });
    });

    await sync.enqueue(change("a"));
    await drained;

    expect([...api.stored.keys()]).toEqual(["a"]);
    sync.close();
  });

  it("取得快取資料：先給 IndexedDB 裡的快取，再給 API 的新資料", async () => {
    const name = dbName();
    const first = createSync({ name, ...offline });
    const seen: string[] = [];
    await first.cached("home", async () => "v1", (d) => seen.push(d));
    first.close();

    const reopened = createSync({ name, ...offline });
    await reopened.cached("home", async () => "v2", (d) => seen.push(d));

    expect(seen).toEqual(["v1", "v1", "v2"]);
    reopened.close();
  });

  it("離線時取得快取資料：有快取就只給快取，沒有快取才丟出錯誤", async () => {
    const name = dbName();
    const sync = createSync({ name, ...offline });
    const fail = async (): Promise<string> => {
      throw new TypeError("Failed to fetch");
    };
    await sync.cached("home", async () => "v1", () => {});

    const seen: string[] = [];
    await sync.cached("home", fail, (d) => seen.push(d));
    expect(seen).toEqual(["v1"]);

    await expect(sync.cached("other", fail, () => {})).rejects.toThrow("Failed to fetch");
    sync.close();
  });
});
