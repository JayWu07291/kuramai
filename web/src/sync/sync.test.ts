import { describe, expect, it } from "vitest";
import type { NewTransaction, Transaction } from "../../../worker/src/transactions";
import { newExpense } from "../test-fixtures";
import { type Change, type Conflict, createSync, type SyncOptions } from "./sync";

const change = (id: string): Change => ({ type: "create", id, body: newExpense({ id, amount: 87 }) });

/** 跟真的 API 一樣用 UUID 去重：同一個 id 送第二次不會多一筆。 */
function fakeApi() {
  const stored = new Map<string, NewTransaction>();
  const attempts: string[] = [];
  /** 依序消耗：每次送出先拿掉第一個，"network" 是網路錯誤，數字是 HTTP 狀態碼，"lost" 是伺服器收到了但回應沒有回來。 */
  const failures: ("network" | "lost" | number)[] = [];
  const send = async ({ body }: Extract<Change, { type: "create" }>) => {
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

  it("有快取但更新失敗時，呼叫端拿得到失敗的原因；更新成功時沒有", async () => {
    const sync = createSync({ name: dbName(), ...offline });
    expect(await sync.cached("home", async () => "v1", () => {})).toEqual({ failed: undefined });

    const expired = Object.assign(new Error("登入已過期，正在重新登入"), { status: 401 });
    const result = await sync.cached("home", async () => Promise.reject(expired), () => {});
    expect(result.failed).toBe(expired);
    sync.close();
  });
});

/** 帶 version 的假 API：修改和刪除要帶伺服器目前的 version，不符時跟真的 API 一樣回 409 並附上目前的版本。 */
function versionedApi() {
  const server = new Map<string, Transaction>();
  const sent: Change[] = [];
  /** 依序消耗：每次送出先拿掉第一個 HTTP 狀態碼。 */
  const failures: number[] = [];
  const put = (id: string, version: number, item = "午餐") =>
    server.set(id, { id, item, amount: 87, version } as Transaction);
  /** 別的裝置改了這筆：伺服器的 version 加一。 */
  const editElsewhere = (id: string, item: string) => {
    const tx = server.get(id)!;
    server.set(id, { ...tx, item, version: tx.version + 1 });
  };
  const send = async (c: Change) => {
    sent.push(c);
    const failure = failures.shift();
    if (failure) throw Object.assign(new Error(`HTTP ${failure}`), { status: failure });
    if (c.type === "create") return void put(c.id, 1, c.body.item);
    const tx = server.get(c.id)!;
    const version = c.type === "update" ? c.patch.version : c.version;
    if (tx.version !== version) throw Object.assign(new Error("HTTP 409"), { status: 409, current: tx });
    if (c.type === "delete") return void server.delete(c.id);
    server.set(c.id, { ...tx, item: c.patch.item ?? tx.item, version: tx.version + 1 });
  };
  return { server, sent, failures, put, editElsewhere, send };
}

const update = (id: string, version: number, item: string): Change => ({
  type: "update",
  id,
  patch: { item, version, source: "mobile" },
  preview: { id, item, amount: 87, version: version + 1 } as Transaction,
});
const remove = (id: string, version: number): Change => ({ type: "delete", id, version, source: "mobile" });

describe("修改、刪除和衝突", () => {
  it("離線時修改和刪除排進 outbox，連線後帶著當時的 version 依序送出", async () => {
    const name = dbName();
    const offlineSync = createSync({ name, ...offline });
    await offlineSync.enqueue(update("a", 3, "晚餐"));
    await offlineSync.enqueue(remove("b", 5));
    expect(await offlineSync.pendingCount()).toBe(2);
    offlineSync.close();

    const api = versionedApi();
    api.put("a", 3);
    api.put("b", 5);
    const sync = createSync({ name, send: api.send, wait: async () => {} });
    await sync.flush();

    expect(api.sent.map((c) => c.type)).toEqual(["update", "delete"]);
    expect(api.server.get("a")).toMatchObject({ item: "晚餐", version: 4 });
    expect(api.server.has("b")).toBe(false);
    expect(await sync.pendingCount()).toBe(0);
    sync.close();
  });

  it("收到 409 時，衝突訂閱者拿到本機和伺服器兩個版本，那筆移出 outbox，不擋住後面的變更", async () => {
    const api = versionedApi();
    api.put("a", 3);
    api.put("b", 1);
    api.editElsewhere("a", "宵夜");
    const sync = createSync({ name: dbName(), send: api.send, wait: async () => {} });
    const seen: Conflict[] = [];
    sync.subscribeConflicts((c) => seen.push(c));

    await sync.enqueue(update("a", 3, "晚餐"));
    await sync.enqueue(update("b", 1, "早餐"));
    await sync.flush();

    expect(seen).toHaveLength(1);
    expect(seen[0].change).toMatchObject({ type: "update", id: "a", patch: { item: "晚餐", version: 3 } });
    expect(seen[0].server).toMatchObject({ id: "a", item: "宵夜", version: 4 });
    expect(api.server.get("b")).toMatchObject({ item: "早餐" });
    expect(await sync.pendingCount()).toBe(0);
    sync.close();
  });

  it("還沒選的衝突存在裝置上，重新整理後仍然拿得到", async () => {
    const name = dbName();
    const api = versionedApi();
    api.put("a", 3);
    api.editElsewhere("a", "宵夜");
    const first = createSync({ name, send: api.send, wait: async () => {} });
    await first.enqueue(remove("a", 3));
    await first.flush();
    first.close();

    const reopened = createSync({ name, ...offline });

    expect(await reopened.conflicts()).toEqual([
      { change: remove("a", 3), server: expect.objectContaining({ id: "a", version: 4 }) },
    ]);
    reopened.close();
  });

  it("同一筆後面還排著的變更一起移出，本機版本是最後一次的變更", async () => {
    const api = versionedApi();
    api.put("a", 3);
    api.editElsewhere("a", "宵夜");
    const name = dbName();
    const offlineSync = createSync({ name, ...offline });
    await offlineSync.enqueue(update("a", 3, "晚餐"));
    await offlineSync.enqueue(update("a", 4, "消夜"));
    offlineSync.close();
    const sync = createSync({ name, send: api.send, wait: async () => {} });

    await sync.flush();

    expect(api.sent).toHaveLength(1);
    expect(await sync.conflicts()).toEqual([
      { change: update("a", 4, "消夜"), server: expect.objectContaining({ item: "宵夜" }) },
    ]);
    expect(await sync.pendingCount()).toBe(0);
    sync.close();
  });

  it("選擇保留本機版本：用伺服器的新 version 重送並成功，衝突清掉", async () => {
    const api = versionedApi();
    api.put("a", 3);
    api.editElsewhere("a", "宵夜");
    const sync = createSync({ name: dbName(), send: api.send, wait: async () => {} });
    await sync.enqueue(update("a", 3, "晚餐"));
    await sync.flush();

    await sync.resolve("a", "local");
    await sync.flush();

    expect(api.sent.at(-1)).toMatchObject({ type: "update", patch: { item: "晚餐", version: 4 }, preview: { version: 5 } });
    expect(api.server.get("a")).toMatchObject({ item: "晚餐", version: 5 });
    expect(await sync.conflicts()).toEqual([]);
    expect(await sync.pendingCount()).toBe(0);
    sync.close();
  });

  it("選擇保留本機的刪除：用伺服器的新 version 重送刪除", async () => {
    const api = versionedApi();
    api.put("a", 3);
    api.editElsewhere("a", "宵夜");
    const sync = createSync({ name: dbName(), send: api.send, wait: async () => {} });
    await sync.enqueue(remove("a", 3));
    await sync.flush();

    await sync.resolve("a", "local");
    await sync.flush();

    expect(api.server.has("a")).toBe(false);
    sync.close();
  });

  it("選擇保留伺服器版本：丟棄本機變更，不再送出", async () => {
    const api = versionedApi();
    api.put("a", 3);
    api.editElsewhere("a", "宵夜");
    const sync = createSync({ name: dbName(), send: api.send, wait: async () => {} });
    await sync.enqueue(update("a", 3, "晚餐"));
    await sync.flush();

    await sync.resolve("a", "server");
    await sync.flush();

    expect(api.sent).toHaveLength(1);
    expect(api.server.get("a")).toMatchObject({ item: "宵夜", version: 4 });
    expect(await sync.conflicts()).toEqual([]);
    sync.close();
  });

  it.each([400, 404])("修改收到 %i 不重試，移出 outbox 並回報給畫面提示", async (status) => {
    const api = versionedApi();
    api.put("a", 3);
    api.failures.push(status);
    const rejected: Change[] = [];
    const sync = createSync({ name: dbName(), send: api.send, wait: async () => {}, onRejected: (c) => rejected.push(c) });

    await sync.enqueue(update("a", 3, "晚餐"));
    await sync.flush();

    expect(api.sent).toHaveLength(1);
    expect(rejected.map((c) => c.id)).toEqual(["a"]);
    expect(await sync.pendingCount()).toBe(0);
    expect(await sync.conflicts()).toEqual([]);
    sync.close();
  });

  it("被拒絕時，同一筆後面還排著的變更也一起移出，不會因為接在被拒絕的那次後面而變成假衝突", async () => {
    const api = versionedApi();
    api.put("a", 3);
    api.put("b", 1);
    const name = dbName();
    const offlineSync = createSync({ name, ...offline });
    await offlineSync.enqueue(update("a", 3, "晚餐"));
    await offlineSync.enqueue(update("b", 1, "早餐"));
    await offlineSync.enqueue(update("a", 4, "消夜"));
    offlineSync.close();
    api.failures.push(400);
    const rejected: string[] = [];
    const sync = createSync({ name, send: api.send, wait: async () => {}, onRejected: (c) => rejected.push(c.id) });

    await sync.flush();

    expect(api.sent.map((c) => c.id)).toEqual(["a", "b"]);
    expect(rejected).toEqual(["a"]);
    expect(await sync.conflicts()).toEqual([]);
    expect(await sync.pendingCount()).toBe(0);
    sync.close();
  });

  it("409 沒有附上伺服器版本時當成一般的拒絕", async () => {
    const api = versionedApi();
    api.put("a", 3);
    api.failures.push(409);
    const rejected: string[] = [];
    const sync = createSync({ name: dbName(), send: api.send, wait: async () => {}, onRejected: (c) => rejected.push(c.id) });

    await sync.enqueue(update("a", 3, "晚餐"));
    await sync.flush();

    expect(rejected).toEqual(["a"]);
    expect(await sync.conflicts()).toEqual([]);
    sync.close();
  });
});
