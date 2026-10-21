/** 離線時排隊等待送出的變更。id 是交易的 UUID，重送時沿用同一個。 */
export type Change = { type: "create"; id: string; body: unknown };

export type Outbox = {
  enqueue(change: Change): Promise<void>;
  pendingCount(): Promise<number>;
  close(): void;
};

const STORE = "outbox";

const done = <T>(request: IDBRequest<T>) =>
  new Promise<T>((resolve, reject) => {
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error);
  });

/** 打開存在 IndexedDB 的 outbox；變更依排入順序保存，重新整理後仍然存在。 */
export async function openOutbox(name = "ledger"): Promise<Outbox> {
  const open = indexedDB.open(name, 1);
  open.onupgradeneeded = () => {
    open.result.createObjectStore(STORE, { autoIncrement: true });
  };
  const db = await done(open);

  const store = (mode: IDBTransactionMode) => db.transaction(STORE, mode).objectStore(STORE);

  return {
    async enqueue(change) {
      await done(store("readwrite").add(change));
    },
    pendingCount: () => done(store("readonly").count()),
    close: () => db.close(),
  };
}
