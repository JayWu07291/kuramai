import type { Transaction } from "../api";
import { formatDate } from "../dates";
import { formatAmount } from "../fx";
import { useSquircle } from "@/components/squircle";
import {
  AlertDialog, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";

/** 刪除交易前的確認：白紙卡片、平滑圓角；只有「刪除」用朱紅，而且一定有文字。記帳頁和現金盤點面板共用。 */
export function DeleteDialog({ open, onOpenChange, tx, deleting, onConfirm }: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  tx: Transaction;
  deleting: boolean;
  onConfirm: () => void;
}) {
  const sq = useSquircle<HTMLDivElement>(18);
  const button = "h-11 rounded-[12px] text-base font-semibold";
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent ref={sq.ref} style={sq.style} size="sm" className="rounded-[18px] bg-card ring-0">
        <AlertDialogHeader>
          <AlertDialogTitle className="text-base font-semibold">刪除這筆交易？</AlertDialogTitle>
          <AlertDialogDescription>
            {formatDate(tx.date)} {tx.kind === "transfer" ? `${tx.fromAccount.name} → ${tx.toAccount.name}` : tx.item}{" "}
            {tx.foreign
              ? `${tx.foreign.currency} ${formatAmount(tx.foreign.amount)}`
              : formatAmount(tx.amount ?? 0)}
            ，刪除後不會出現在列表和月份彙總裡。
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter className="border-t-0 bg-transparent">
          <AlertDialogCancel variant="secondary" className={button}>取消</AlertDialogCancel>
          <Button variant="destructive" className={button} disabled={deleting} onClick={onConfirm}>刪除</Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
