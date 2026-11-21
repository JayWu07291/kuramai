import type { NewTransaction, Source, Transaction, TransactionPatch } from "../../../worker/src/transactions";

export type Change =
  | { type: "create"; id: string; body: NewTransaction; preview?: Transaction }
  | { type: "update"; id: string; patch: TransactionPatch; preview?: Transaction }
  | { type: "delete"; id: string; version: number; source: Source; preview?: Transaction };

export type Conflict = { change: Extract<Change, { type: "update" | "delete" }>; server: Transaction };

export type Keep = "local" | "server";

export type SyncOptions = {
  name?: string;
  send(change: Change): Promise<void>;
  wait?(ms: number): Promise<void>;
  onRejected?(change: Change, error: unknown): void;
};

export type Sync = {
  enqueue(change: Change): Promise<void>;
  pendingCount(): Promise<number>;
  pending(): Promise<Change[]>;
  subscribe(listener: () => void): () => void;
  conflicts(): Promise<Conflict[]>;
  subscribeConflicts(listener: (conflict: Conflict) => void): () => void;
  resolve(id: string, keep: Keep): Promise<void>;
  cached<T>(
    key: string,
    load: () => Promise<T>,
    show: (data: T, fromCache: boolean) => void,
  ): Promise<{ failed: unknown }>;
  flush(): Promise<void>;
  close(): void;
};

const OUTBOX = "outbox";
const CACHE = "cache";
const CONFLICTS = "conflicts";
const MAX_BACKOFF = 60_000;

const backoff = (attempt: number) => Math.min(1000 * 2 ** attempt, MAX_BACKOFF);

const TRANSIENT_4XX = new Set([401, 403, 408, 429]);

const isRejection = (err: unknown) => {
  const status = (err as { status?: unknown } | null)?.status;
  return typeof status === "number" && status >= 400 && status < 500 && !TRANSIENT_4XX.has(status);
};

const serverTransaction = (err: unknown) => {
  const { status, current } = (err ?? {}) as { status?: unknown; current?: Transaction };
  return status === 409 && current ? current : null;
};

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

export function createSync({ name = "ledger", send, wait = sleep, onRejected }: SyncOptions): Sync {
  const db = openDb(name);
  const listeners = new Set<() => void>();
  const notify = () => listeners.forEach((l) => l());
  const conflictListeners = new Set<(conflict: Conflict) => void>();
  const store = async (storeName: string, mode: IDBTransactionMode) =>
    (await db).transaction(storeName, mode).objectStore(storeName);

  const first = async () => {
    const cursor = await done((await store(OUTBOX, "readonly")).openCursor());
    return cursor ? { key: cursor.key, change: cursor.value as Change } : null;
  };
  const remove = async (key: IDBValidKey) => {
    await done((await store(OUTBOX, "readwrite")).delete(key));
    notify();
  };

  const atomically = async (body: (tx: IDBTransaction) => void) => {
    const tx = (await db).transaction([OUTBOX, CONFLICTS], "readwrite");
    await new Promise<void>((resolve, reject) => {
      tx.oncomplete = () => resolve();
      tx.onerror = () => reject(tx.error);
      tx.onabort = () => reject(tx.error);
      body(tx);
    });
  };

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

  const parkConflict = async (id: string, server: Transaction) => {
    let found: Conflict | undefined;
    await withdraw(id, (last, tx) => {
      found = { change: last as Conflict["change"], server };
      tx.objectStore(CONFLICTS).put(found, id);
    });
    notify();
    if (found) conflictListeners.forEach((l) => l(found!));
  };

  let running: Promise<void> | null = null;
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
