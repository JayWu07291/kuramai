import { useEffect, useState } from "react";
import { toast } from "sonner";
import { createTransaction, type Transaction } from "./api";
import { createSync } from "./sync/sync";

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

/** 整個 App 共用的同步模組：新增交易都經過它的 outbox。 */
export const sync = createSync({
  send: async (change) => {
    await createTransaction(change.body);
  },
  wait: waitOrOnline,
  onRejected: (change, err) => {
    const item = change.preview?.item ?? "一筆交易";
    toast.error(`「${item}」沒有記上：${(err as Error).message}`);
  },
});

// 上次關掉 App 時還沒送出的，打開時接著送。
void sync.flush();
addEventListener("online", () => void sync.flush());

/** 還在排隊的交易，在伺服器回傳之前先給畫面顯示。 */
export const queuedTransactions = async () =>
  (await sync.pending()).flatMap((c) => (c.preview ? [c.preview] : []));

/** 還在排隊的交易；outbox 有增減時更新。 */
export function useQueuedTransactions() {
  const [queued, setQueued] = useState<Transaction[]>([]);
  useEffect(() => {
    let current = true;
    const load = () =>
      queuedTransactions().then((txs) => {
        // 內容沒變時沿用同一個陣列，首頁才不會多載入一次。
        const ids = txs.map((t) => t.id).join();
        if (current) setQueued((prev) => (prev.map((t) => t.id).join() === ids ? prev : txs));
      });
    void load();
    const unsubscribe = sync.subscribe(() => void load());
    return () => {
      current = false;
      unsubscribe();
    };
  }, []);
  return queued;
}
