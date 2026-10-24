import { useEffect, useState } from "react";
import { toast } from "sonner";
import { ApiFailure, createTransaction, deleteTransaction, fetchTransaction, type Transaction, updateTransaction } from "./api";
import { type Change, type Conflict, createSync, type Keep } from "./sync/sync";

/** 退避等待到時間，或是重新連線就提早結束，馬上重送。 */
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

/** 整個 App 共用的同步模組：新增、修改和刪除交易都經過它的 outbox。 */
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

// 上次關掉 App 時還沒送出的，打開時接著送。
void sync.flush();
addEventListener("online", () => void sync.flush());

/**
 * 編輯頁要改的交易。還有排隊中的修改時用修改後的樣子（離線改了又改，version 也接得上）；
 * 否則向 API 讀，離線讀不到時用首頁帶過來的那筆（fallback）。
 */
export async function loadTransaction(id: string, fallback?: Transaction): Promise<Transaction> {
  const last = (await sync.pending()).filter((c) => c.id === id).at(-1);
  if (last?.type === "delete") throw new Error("這筆交易已經刪除，等待送出");
  if (last?.preview) return last.preview;
  try {
    return await fetchTransaction(id);
  } catch (err) {
    // 伺服器回了錯誤（例如 404）就照實顯示；網路錯誤才用首頁帶過來的。
    if (err instanceof ApiFailure || !fallback) throw err;
    return fallback;
  }
}

/** 還在排隊的變更；outbox 有增減時更新。 */
export function usePendingChanges() {
  const [pending, setPending] = useState<Change[]>([]);
  useEffect(() => {
    let current = true;
    const load = () =>
      sync.pending().then((changes) => {
        // 內容沒變時沿用同一個陣列，首頁才不會多載入一次。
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

/** 還沒選要保留哪一版的衝突，和選版本的函式；收到 409 時更新。 */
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
