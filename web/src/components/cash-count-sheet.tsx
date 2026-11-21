import { useEffect, useState } from "react";
import { cashCountHint, formatBalance, formatForeign, parseCashAmount } from "../accounts";
import { type CashCountTransaction, countCash, deleteTransaction, deviceSource, recountCash } from "../api";
import { today } from "../dates";
import { formatAmount } from "../fx";
import { HOME_CURRENCY } from "../../../worker/src/currency";
import { DeleteDialog } from "@/components/delete-dialog";
import { PaperCard, PaperInput, Sheet, SheetAction } from "@/components/paper";
import { Field, useSubmit } from "@/components/sheet-form";
import { Button } from "@/components/ui/button";

export type CashCountTarget = {
  account: { id: number; name: string; currency: string };
  editing: CashCountTransaction | null;
};

type CashPreview = { key: string; bookBalance: number; difference: number; homeDifference: number | null };

const actualText = (tx: CashCountTransaction) => (tx.foreign ? String(tx.actualAmount) : formatAmount(tx.actualAmount));

export function CashCountSheet({ target, onClose, onSaved }: {
  target: CashCountTarget | null;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [amount, setAmount] = useState("");
  const [date, setDate] = useState(today());
  const [preview, setPreview] = useState<CashPreview | null>(null);
  const [previewError, setPreviewError] = useState<string | null>(null);
  const [confirmingDelete, setConfirmingDelete] = useState(false);
  const [busy, run] = useSubmit(onSaved, onClose);
  const account = target?.account ?? null;
  const editing = target?.editing ?? null;

  useEffect(() => {
    if (!target) return;
    setAmount(target.editing ? actualText(target.editing) : "");
    setDate(target.editing?.date ?? today());
    setPreview(null);
    setConfirmingDelete(false);
  }, [target]);

  const foreign = account !== null && account.currency !== HOME_CURRENCY;
  const actual = parseCashAmount(amount, foreign ? 2 : 0);
  const key = `${account?.id}|${editing?.id}|${actual}|${date}`;

  useEffect(() => {
    setPreviewError(null);
    if (!account || actual === null) return;
    let stale = false;
    const timer = setTimeout(() => {
      (editing ? recountCash(editing.id, editing.version, actual, date, true) : countCash(account.id, actual, date, true))
        .then((r) => !stale && setPreview({ key, bookBalance: r.bookBalance, difference: r.difference, homeDifference: r.homeDifference }))
        .catch((err: Error) => !stale && setPreviewError(err.message));
    }, 300);
    return () => {
      stale = true;
      clearTimeout(timer);
    };
  }, [account, editing, actual, date, key]);

  const fresh = preview?.key === key ? preview : null;
  const amountProblem =
    amount.trim() !== "" && actual === null ? (foreign ? "實際金額最多兩位小數，不能是負數" : "實際金額必須是大於等於 0 的整數") : null;
  const problem = amountProblem ?? previewError;
  const displayed = actual === null ? null : preview;

  const submit = () => {
    if (!account || actual === null || !fresh) return;
    void run(async () => {
      const { difference, homeDifference } = editing
        ? await recountCash(editing.id, editing.version, actual, date, false)
        : await countCash(account.id, actual, date, false);
      if (difference === 0) return editing ? "錢包和帳上一樣，刪除了這筆盤點" : "錢包和帳上一樣，沒有記入";
      return homeDifference === null
        ? "記下了差額，台幣金額之後補上"
        : `記下 ${formatBalance(homeDifference)} 元的未記錄的現金支出`;
    });
  };

  const remove = () => {
    if (!editing) return;
    void run(async () => {
      await deleteTransaction(editing.id, { version: editing.version, source: deviceSource() });
      return "刪除了這筆盤點";
    });
  };

  return (
    <Sheet
      open={target !== null}
      onClose={onClose}
      title={`盤點${account?.name ?? "現金"}`}
      action={
        fresh?.difference === 0 && !editing ? (
          <SheetAction onClick={onClose}>完成</SheetAction>
        ) : (
          <SheetAction onClick={submit} disabled={busy || !fresh}>記入</SheetAction>
        )
      }
    >
      <div className="flex gap-3">
        <Field label={foreign ? `錢包裡的 ${account.currency}` : "錢包裡的現金"}>
          <PaperInput
            value={amount}
            onChange={(e) => setAmount(e.target.value)}
            inputMode={foreign ? "decimal" : "numeric"}
            placeholder="0"
            aria-invalid={amountProblem !== null}
            className="tabular-nums"
          />
        </Field>
        <Field label="盤點日">
          <PaperInput type="date" value={date} onChange={(e) => e.target.value && setDate(e.target.value)} />
        </Field>
      </div>
      <div className="mt-2 flex flex-col gap-2">
        <PaperCard>
          <dl>
            <div className="flex h-11 flex-wrap content-center items-baseline justify-between border-b">
              <dt className="text-sm text-muted-foreground">帳上餘額</dt>
              <dd className="text-base text-muted-foreground tabular-nums">
                {displayed
                  ? foreign
                    ? formatForeign(account.currency, displayed.bookBalance)
                    : formatBalance(displayed.bookBalance)
                  : "—"}
              </dd>
            </div>
            <div className="flex h-11 flex-wrap content-center items-baseline justify-between">
              <dt className="text-sm text-muted-foreground">未記錄的現金支出</dt>
              <dd className={`text-base tabular-nums ${displayed && displayed.difference !== 0 ? "text-expense" : ""}`}>
                {displayed && displayed.homeDifference !== null ? formatBalance(displayed.homeDifference) : "—"}
              </dd>
            </div>
          </dl>
        </PaperCard>
        <p className={`h-4 truncate text-xs leading-4 ${problem ? "text-destructive" : "text-muted-foreground"}`}>
          {problem ??
            cashCountHint(
              displayed ? displayed.difference : null,
              foreign && displayed ? { currency: account.currency, homeDifference: displayed.homeDifference } : undefined,
              editing !== null,
            )}
        </p>
      </div>
      {editing && (
        <>
          <Button
            variant="ghost"
            disabled={busy}
            className="mt-2 h-11 rounded-[12px] bg-card text-sm font-normal text-destructive hover:bg-card"
            onClick={() => setConfirmingDelete(true)}
          >
            刪除這筆盤點
          </Button>
          <DeleteDialog
            open={confirmingDelete}
            onOpenChange={setConfirmingDelete}
            tx={editing}
            deleting={busy}
            onConfirm={remove}
          />
        </>
      )}
    </Sheet>
  );
}
