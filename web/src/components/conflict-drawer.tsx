import { useState } from "react";
import { toast } from "sonner";
import type { Transaction } from "../api";
import { formatDate } from "../dates";
import { formatAmount } from "../fx";
import { useConflicts } from "../offline";
import type { Conflict, Keep } from "../sync/sync";
import { TOP_CORNERS } from "@/components/paper";
import { useSquircle } from "@/components/squircle";
import { Drawer, DrawerContent, DrawerDescription, DrawerTitle } from "@/components/ui/drawer";

type Row = { label: string; value: string };

/** 支出、收入的金額：外幣交易寫原幣金額和估算，例如「−JPY 180（≈ NT$38）」。 */
function categorizedAmount(tx: Exclude<Transaction, { kind: "transfer" }>): string {
  const sign = tx.kind === "income" ? "+" : "−";
  if (!tx.foreign) return `${sign}${formatAmount(tx.amount ?? 0)}`;
  const twd = tx.amount === null ? "估算金額還沒算出來" : `≈ NT${formatAmount(tx.amount)}`;
  return `${sign}${tx.foreign.currency} ${formatAmount(tx.foreign.amount)}（${twd}）`;
}

/**
 * 並排比較的欄位；支出、收入的金額帶正負號，轉帳不帶，沒有的值寫「—」。
 * 轉帳不能改成支出或收入，所以兩版的欄位一定對得上。
 */
const rowsOf = (tx: Transaction): Row[] => [
  { label: "日期", value: formatDate(tx.date) },
  ...(tx.kind === "transfer"
    ? [
      { label: "品項", value: tx.item || "轉帳" },
      {
        label: "金額",
        // 兌換寫出付出和換到的金額。
        value: tx.exchange
          ? `${tx.exchange.from.currency} ${formatAmount(tx.exchange.from.amount)} → ${tx.exchange.to.currency} ${formatAmount(tx.exchange.to.amount)}`
          : tx.amount.toLocaleString(),
      },
      { label: "轉出", value: tx.fromAccount.name },
      { label: "轉入", value: tx.toAccount.name },
    ]
    : [
      { label: "品項", value: tx.item || tx.category.name },
      { label: "金額", value: categorizedAmount(tx) },
      { label: "小類", value: tx.category.name },
      { label: "帳戶", value: tx.kind === "cash_count" ? tx.account.name : tx.paymentAccount.name },
    ]),
  { label: "備註", value: tx.note ?? "—" },
  { label: "標籤", value: tx.tags.length ? tx.tags.map((t) => `#${t.name}`).join(" ") : "—" },
];

/**
 * 一個版本的白紙卡片，整張是點擊區。和另一版不同的欄位用墨水色加粗，相同的用淡色，一眼看出差在哪。
 * rows 是 null 時這一版是刪除。
 */
function VersionCard({ title, rows, other, disabled, onKeep }: {
  title: string;
  rows: Row[] | null;
  other: Row[] | null;
  disabled: boolean;
  onKeep: () => void;
}) {
  const sq = useSquircle<HTMLButtonElement>(18);
  return (
    <button
      ref={sq.ref}
      style={sq.style}
      type="button"
      disabled={disabled}
      onClick={onKeep}
      className="flex min-w-0 flex-col gap-3 rounded-[18px] bg-card p-3 text-left active:bg-muted disabled:opacity-60"
    >
      <span className="text-xs text-muted-foreground">{title}</span>
      {rows ? (
        <dl className="flex flex-col gap-2">
          {rows.map((row, i) => {
            // 另一版是刪除時沒得比，照一般字重顯示。
            const style = !other ? "" : other[i]?.value !== row.value ? "font-semibold" : "text-muted-foreground";
            return (
              <div key={row.label}>
                <dt className="text-xs text-muted-foreground">{row.label}</dt>
                <dd className={`text-sm break-words ${style}`}>{row.value}</dd>
              </div>
            );
          })}
        </dl>
      ) : (
        <span className="text-sm font-semibold text-expense">刪除這筆交易</span>
      )}
      <span className="mt-auto flex h-11 items-center text-sm font-semibold text-primary">保留這一版</span>
    </button>
  );
}

/** 一筆衝突：這台裝置的版本和伺服器的版本並排。 */
function ConflictChoice({ conflict, onResolve }: {
  conflict: Conflict;
  onResolve: (keep: Keep) => Promise<void>;
}) {
  const [busy, setBusy] = useState(false);
  const { change, server } = conflict;
  // 刪除沒有修改後的樣子；修改的 preview 一定有（記帳頁排入時就帶了），沒有時退回只顯示伺服器的欄位。
  const local = change.type === "delete" ? null : rowsOf(change.preview ?? server);
  const remote = rowsOf(server);
  const keep = async (choice: Keep) => {
    setBusy(true);
    try {
      await onResolve(choice);
    } catch (err) {
      toast.error((err as Error).message);
      setBusy(false);
    }
  };
  return (
    <div className="grid grid-cols-2 gap-3">
      <VersionCard title="這台裝置" rows={local} other={remote} disabled={busy} onKeep={() => void keep("local")} />
      <VersionCard title="別的裝置" rows={remote} other={local} disabled={busy} onKeep={() => void keep("server")} />
    </div>
  );
}

/**
 * 兩台裝置改了同一筆時，從底部滑出讓使用者選要保留哪一版。沒有「取消」：
 * 不選的話這台的變更送不出去，所以面板不能滑掉，一次處理一筆。
 */
export function ConflictDrawer() {
  const [conflicts, resolve] = useConflicts();
  const sq = useSquircle<HTMLDivElement>(TOP_CORNERS);
  const conflict = conflicts[0];
  return (
    <Drawer open={conflict !== undefined} onOpenChange={() => {}} disablePointerDismissal>
      <DrawerContent
        ref={sq.ref}
        style={sq.style}
        className="border-0 bg-secondary [--drawer-bleed-background:var(--color-secondary)]"
      >
        <div className="flex flex-col gap-1 border-b border-rule px-4 py-3">
          <DrawerTitle className="text-base font-semibold">這筆交易在別的裝置改過了</DrawerTitle>
          <DrawerDescription className="text-sm text-muted-foreground">
            選要保留哪一版{conflicts.length > 1 ? `，還有 ${conflicts.length - 1} 筆要選` : ""}
          </DrawerDescription>
        </div>
        <div className="overflow-y-auto px-4 pt-3 pb-[calc(16px+env(safe-area-inset-bottom))]">
          {conflict && (
            <ConflictChoice
              key={conflict.change.id}
              conflict={conflict}
              onResolve={(keep) => resolve(conflict.change.id, keep)}
            />
          )}
        </div>
      </DrawerContent>
    </Drawer>
  );
}
