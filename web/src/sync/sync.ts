import type { NewTransaction, Transaction } from "../../../worker/src/transactions";

/**
 * 排隊等待送出的變更。id 是交易的 UUID，重送時沿用同一個，伺服器靠它去重。
 * preview 是畫面在送出前先顯示的樣子。
 */
export type Change = { type: "create"; id: string; body: NewTransaction; preview?: Transaction };

export type SyncOptions = {
  /** IndexedDB 的資料庫名稱。 */
  name?: string;
  /** 把一筆變更送到 API；失敗時丟出錯誤，帶 status 的是 HTTP 錯誤，其他當成網路錯誤。 */
  send(change: Change): Promise<void>;
  /** 重試前的退避等待；畫面那邊可以在重新連線時提早結束。 */
  wait?(ms: number): Promise<void>;
  /** 伺服器拒絕（401、403、408、429 以外的 4xx）的變更，重送也不會成功，已經從 outbox 移除。 */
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
  /**
   * 取得快取資料：有快取就先用 show 顯示（fromCache 是 true），再呼叫 load 向 API 更新快取並再顯示一次。
   * load 失敗時，有快取就當作離線、不丟錯誤；沒有快取才丟出。
   */
  cached<T>(key: string, load: () => Promise<T>, show: (data: T, fromCache: boolean) => void): Promise<void>;
  /** 依序送出 outbox 裡的變更，直到清空。重複呼叫時共用同一輪。 */
  flush(): Promise<void>;
  close(): void;
};

const OUTBOX = "outbox";
const CACHE = "cache";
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

const done = <T>(request: IDBRequest<T>) =>
  new Promise<T>((resolve, reject) => {
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error);
  });

function openDb(name: string) {
  const open = indexedDB.open(name, 2);
  open.onupgradeneeded = () => {
    const db = open.result;
    if (!db.objectStoreNames.contains(OUTBOX)) db.createObjectStore(OUTBOX, { autoIncrement: true });
    if (!db.objectStoreNames.contains(CACHE)) db.createObjectStore(CACHE);
  };
  return done(open);
}

/** 建立同步模組。outbox 和快取存在 IndexedDB，重新整理頁面後仍然存在；不依賴任何畫面元件。 */
export function createSync({ name = "ledger", send, wait = sleep, onRejected }: SyncOptions): Sync {
  const db = openDb(name);
  const listeners = new Set<() => void>();
  const notify = () => listeners.forEach((l) => l());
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
        if (isRejection(err)) {
          await remove(next.key);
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

  return {
    async enqueue(change) {
      await done((await store(OUTBOX, "readwrite")).add(change));
      notify();
      // 送出失敗會在 drain 裡重試，這裡不等它。
      void flush().catch(() => {});
    },
    pendingCount: async () => done((await store(OUTBOX, "readonly")).count()),
    pending: async () => done((await store(OUTBOX, "readonly")).getAll()) as Promise<Change[]>,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    async cached(key, load, show) {
      const hit = await done((await store(CACHE, "readonly")).get(key));
      if (hit !== undefined) show(hit, true);
      let fresh;
      try {
        fresh = await load();
      } catch (err) {
        if (hit !== undefined) return;
        throw err;
      }
      await done((await store(CACHE, "readwrite")).put(fresh, key));
      show(fresh, false);
    },
    flush,
    close: () => void db.then((d) => d.close()),
  };
}

const sleep = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));
