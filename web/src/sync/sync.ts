import type { NewTransaction, Source, Transaction, TransactionPatch } from "../../../worker/src/transactions";

/**
 * 排隊等待送出的變更。id 是交易的 UUID，新增重送時沿用同一個，伺服器靠它去重；
 * 修改和刪除帶著排入當時看到的 version，伺服器已經是別的版本時回 409。
 * preview 是畫面在送出前先顯示的樣子（刪除時是刪除前的樣子）。
 */
export type Change =
  | { type: "create"; id: string; body: NewTransaction; preview?: Transaction }
  | { type: "update"; id: string; patch: TransactionPatch; preview?: Transaction }
  | { type: "delete"; id: string; version: number; source: Source; preview?: Transaction };

/** 兩台裝置改了同一筆：change 是這台裝置的版本（同一筆最後一次的變更），server 是伺服器目前的版本。 */
export type Conflict = { change: Extract<Change, { type: "update" | "delete" }>; server: Transaction };

/** 衝突時保留哪一版：這台裝置的（local）或伺服器上的（server）。 */
export type Keep = "local" | "server";

export type SyncOptions = {
  /** IndexedDB 的資料庫名稱。 */
  name?: string;
  /** 把一筆變更送到 API；失敗時丟出錯誤，帶 status 的是 HTTP 錯誤，其他當成網路錯誤。 */
  send(change: Change): Promise<void>;
  /** 重試前的退避等待；畫面那邊可以在重新連線時提早結束。 */
  wait?(ms: number): Promise<void>;
  /**
   * 伺服器拒絕（401、403、408、429 以外的 4xx，以及沒附上伺服器版本的 409）的變更，重送也不會成功，
   * 已經和同一筆後面還排著的變更一起從 outbox 移除。
   */
  onRejected?(change: Change, error: unknown): void;
};

export type Sync = {
  /** 排入變更：寫進 outbox 後就回來，接著在背景依序送出。 */
  enqueue(change: Change): Promise<void>;
  /** 還在排隊的筆數。 */
  pendingCount(): Promise<number>;
  /** 還在排隊的變更，依排入順序。 */
  pending(): Promise<Change[]>;
  /** 待送的變更有增減時通知；回傳取消訂閱的函式。 */
  subscribe(listener: () => void): () => void;
  /** 還沒選要保留哪一版的衝突。 */
  conflicts(): Promise<Conflict[]>;
  /** 收到 409 時通知：本機和伺服器兩個版本。回傳取消訂閱的函式。 */
  subscribeConflicts(listener: (conflict: Conflict) => void): () => void;
  /**
   * 選要保留哪一版：local 用伺服器目前的 version 重新排入這台裝置的變更，server 直接丟棄。
   * id 是交易的 UUID；沒有這筆衝突時什麼都不做。
   */
  resolve(id: string, keep: Keep): Promise<void>;
  /**
   * 取得快取資料：有快取就先用 show 顯示（fromCache 是 true），再呼叫 load 向 API 更新快取並再顯示一次。
   * load 失敗時，有快取就不丟錯誤，回傳的 failed 是失敗的原因，畫面停在快取（舊資料）上；沒有快取才丟出。
   * 更新成功時 failed 是 undefined。
   */
  cached<T>(
    key: string,
    load: () => Promise<T>,
    show: (data: T, fromCache: boolean) => void,
  ): Promise<{ failed: unknown }>;
  /** 依序送出 outbox 裡的變更，直到清空。重複呼叫時共用同一輪。 */
  flush(): Promise<void>;
  close(): void;
};

const OUTBOX = "outbox";
const CACHE = "cache";
/** 收到 409、等使用者選版本的變更，key 是交易的 UUID。 */
const CONFLICTS = "conflicts";
const MAX_BACKOFF = 60_000;

/** 第 n 次重試前等多久：1、2、4、8 秒……最多一分鐘。 */
const backoff = (attempt: number) => Math.min(1000 * 2 ** attempt, MAX_BACKOFF);

/** 過一陣子可能就好的 4xx：沒登入或 Cloudflare Access 登入過期、逾時、太頻繁。 */
const TRANSIENT_4XX = new Set([401, 403, 408, 429]);

/** 伺服器拒絕（其他 4xx），重送結果也一樣；網路錯誤、5xx 和暫時的 4xx 才重試。 */
const isRejection = (err: unknown) => {
  const status = (err as { status?: unknown } | null)?.status;
  return typeof status === "number" && status >= 400 && status < 500 && !TRANSIENT_4XX.has(status);
};

/** 409 附上的伺服器目前那一筆（api.ts 的 ApiFailure.current）；不是這種錯誤時是 null。 */
const serverTransaction = (err: unknown) => {
  const { status, current } = (err ?? {}) as { status?: unknown; current?: Transaction };
  return status === 409 && current ? current : null;
};

/** 換成伺服器目前的 version，送出後伺服器的版本會再加一。 */
function rebase(change: Conflict["change"], server: Transaction): Change {
  const preview = change.preview && { ...change.preview, version: server.version + 1 };
  return change.type === "update"
    ? { ...change, patch: { ...change.patch, version: server.version }, preview }
    : { ...change, version: server.version };
}

const done = <T>(request: IDBRequest<T>) =>
  new Promise<T>((resolve, reject) => {
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error);
  });

function openDb(name: string) {
  const open = indexedDB.open(name, 3);
  open.onupgradeneeded = () => {
    const db = open.result;
    if (!db.objectStoreNames.contains(OUTBOX)) db.createObjectStore(OUTBOX, { autoIncrement: true });
    if (!db.objectStoreNames.contains(CACHE)) db.createObjectStore(CACHE);
    if (!db.objectStoreNames.contains(CONFLICTS)) db.createObjectStore(CONFLICTS);
  };
  return done(open);
}

/** 建立同步模組。outbox 和快取存在 IndexedDB，重新整理頁面後仍然存在；不依賴任何畫面元件。 */
export function createSync({ name = "ledger", send, wait = sleep, onRejected }: SyncOptions): Sync {
  const db = openDb(name);
  const listeners = new Set<() => void>();
  const notify = () => listeners.forEach((l) => l());
  const conflictListeners = new Set<(conflict: Conflict) => void>();
  const store = async (storeName: string, mode: IDBTransactionMode) =>
    (await db).transaction(storeName, mode).objectStore(storeName);

  /** 排在最前面的變更和它的 key；outbox 空了是 null。 */
  const first = async () => {
    const cursor = await done((await store(OUTBOX, "readonly")).openCursor());
    return cursor ? { key: cursor.key, change: cursor.value as Change } : null;
  };
  const remove = async (key: IDBValidKey) => {
    await done((await store(OUTBOX, "readwrite")).delete(key));
    notify();
  };

  /** body 排入的請求在同一個 IndexedDB 交易裡做完，中途關掉 App 也不會只做一半。 */
  const atomically = async (body: (tx: IDBTransaction) => void) => {
    const tx = (await db).transaction([OUTBOX, CONFLICTS], "readwrite");
    await new Promise<void>((resolve, reject) => {
      tx.oncomplete = () => resolve();
      tx.onerror = () => reject(tx.error);
      tx.onabort = () => reject(tx.error);
      body(tx);
    });
  };

  /**
   * 把同一筆的變更全部移出 outbox。排在最前面那次送不出去時，後面的都是接著它做的
   * （version 接在它後面），送出也不會成功。移完後在同一個交易裡把最後一次的變更交給 then。
   */
  const withdraw = (id: string, then?: (last: Change, tx: IDBTransaction) => void) =>
    atomically((tx) => {
      let last: Change | undefined;
      const request = tx.objectStore(OUTBOX).openCursor();
      request.onsuccess = () => {
        const cursor = request.result;
        if (!cursor) return void (last && then?.(last, tx));
        if ((cursor.value as Change).id === id) {
          last = cursor.value as Change;
          cursor.delete();
        }
        cursor.continue();
      };
    });

  /** 收到 409：本機版本取同一筆最後一次的變更，和伺服器版本一起存起來等使用者選。 */
  const parkConflict = async (id: string, server: Transaction) => {
    let found: Conflict | undefined;
    await withdraw(id, (last, tx) => {
      // 衝突的那次是修改或刪除，同一筆不會在它後面再排新增。
      found = { change: last as Conflict["change"], server };
      tx.objectStore(CONFLICTS).put(found, id);
    });
    notify();
    if (found) conflictListeners.forEach((l) => l(found!));
  };

  let running: Promise<void> | null = null;
  /** 這一輪送出中又有新的變更排入：讀到 outbox 空了也要再看一次。 */
  let again = false;

  const drain = async () => {
    let attempt = 0;
    for (;;) {
      again = false;
      const next = await first();
      if (!next) {
        if (again) continue;
        return;
      }
      try {
        await send(next.change);
        attempt = 0;
        await remove(next.key);
      } catch (err) {
        const server = serverTransaction(err);
        if (server && next.change.type !== "create") {
          await parkConflict(next.change.id, server);
        } else if (isRejection(err)) {
          await withdraw(next.change.id);
          notify();
          onRejected?.(next.change, err);
        } else {
          await wait(backoff(attempt++));
        }
      }
    }
  };

  const flush = () => {
    again = true;
    running ??= drain().finally(() => {
      running = null;
    });
    return running;
  };

  const enqueue = async (change: Change) => {
    await done((await store(OUTBOX, "readwrite")).add(change));
    notify();
    // 送出失敗會在 drain 裡重試，這裡不等它。
    void flush().catch(() => {});
  };

  return {
    enqueue,
    pendingCount: async () => done((await store(OUTBOX, "readonly")).count()),
    pending: async () => done((await store(OUTBOX, "readonly")).getAll()) as Promise<Change[]>,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    conflicts: async () => done((await store(CONFLICTS, "readonly")).getAll()) as Promise<Conflict[]>,
    subscribeConflicts(listener) {
      conflictListeners.add(listener);
      return () => conflictListeners.delete(listener);
    },
    async resolve(id, keep) {
      // 清掉衝突和重新排入在同一個交易裡，中途關掉 App 也不會弄丟這台的版本。
      let requeued = false;
      await atomically((tx) => {
        const conflicts = tx.objectStore(CONFLICTS);
        const request = conflicts.get(id);
        request.onsuccess = () => {
          const found = request.result as Conflict | undefined;
          if (!found) return;
          conflicts.delete(id);
          if (keep === "server") return;
          tx.objectStore(OUTBOX).add(rebase(found.change, found.server));
          requeued = true;
        };
      });
      if (!requeued) return;
      notify();
      void flush().catch(() => {});
    },
    async cached(key, load, show) {
      const hit = await done((await store(CACHE, "readonly")).get(key));
      if (hit !== undefined) show(hit, true);
      let fresh;
      try {
        fresh = await load();
      } catch (err) {
        if (hit !== undefined) return { failed: err };
        throw err;
      }
      await done((await store(CACHE, "readwrite")).put(fresh, key));
      show(fresh, false);
      return { failed: undefined };
    },
    flush,
    close: () => void db.then((d) => d.close()),
  };
}

const sleep = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));
