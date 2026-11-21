import { useEffect, useState } from "react";
import { toast } from "sonner";
import { ApiFailure, createTransaction, deleteTransaction, fetchTransaction, type Transaction, updateTransaction } from "./api";
import { type Change, type Conflict, createSync, type Keep } from "./sync/sync";

const waitOrOnline = (ms: number) =>
  new Promise<void>((resolve) => {
    const finish = () => {
      clearTimeout(timer);
      removeEventListener("online", finish);
      resolve();
    };
    const timer = setTimeout(finish, ms);
    addEventListener("online", finish);
  });

const REJECTED = { create: "沒有記上", update: "沒有改成", delete: "沒有刪掉" } as const;

export const sync = createSync({
  send: async (change) => {
    if (change.type === "create") await createTransaction(change.body);
    else if (change.type === "update") await updateTransaction(change.id, change.patch);
    else await deleteTransaction(change.id, { version: change.version, source: change.source });
  },
  wait: waitOrOnline,
  onRejected: (change, err) => {
    const item = change.preview?.item ?? "一筆交易";
    toast.error(`「${item}」${REJECTED[change.type]}：${(err as Error).message}`);
  },
});

void sync.flush();
addEventListener("online", () => void sync.flush());

export async function loadTransaction(id: string, fallback?: Transaction): Promise<Transaction> {
  const last = (await sync.pending()).filter((c) => c.id === id).at(-1);
  if (last?.type === "delete") throw new Error("這筆交易已經刪除，等待送出");
  if (last?.preview) return last.preview;
  try {
    return await fetchTransaction(id);
  } catch (err) {
    if (err instanceof ApiFailure || !fallback) throw err;
    return fallback;
  }
}

export function usePendingChanges() {
  const [pending, setPending] = useState<Change[]>([]);
  useEffect(() => {
    let current = true;
    const load = () =>
      sync.pending().then((changes) => {
        const key = (cs: Change[]) => cs.map((c) => `${c.type}:${c.id}`).join();
        if (current) setPending((prev) => (key(prev) === key(changes) ? prev : changes));
      });
    void load();
    const unsubscribe = sync.subscribe(() => void load());
    return () => {
      current = false;
      unsubscribe();
    };
  }, []);
  return pending;
}

export function useConflicts() {
  const [conflicts, setConflicts] = useState<Conflict[]>([]);
  useEffect(() => {
    let current = true;
    const load = () => sync.conflicts().then((cs) => current && setConflicts(cs));
    void load();
    const unsubscribe = sync.subscribeConflicts(() => void load());
    return () => {
      current = false;
      unsubscribe();
    };
  }, []);
  const resolve = async (id: string, keep: Keep) => {
    await sync.resolve(id, keep);
    setConflicts((cs) => cs.filter((c) => c.change.id !== id));
  };
  return [conflicts, resolve] as const;
}
