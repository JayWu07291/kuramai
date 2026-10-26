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

/** 要盤點的現金帳戶；editing 是要修改的那筆盤點，新增時是 null。 */
export type CashCountTarget = {
  account: { id: number; name: string; currency: string };
  editing: CashCountTransaction | null;
};

type CashPreview = { key: string; bookBalance: number; difference: number; homeDifference: number | null };

/** 修改盤點時帶入的實際金額：外幣可以有兩位小數，不加千分位，和輸入時一樣。 */
const actualText = (tx: CashCountTransaction) => (tx.foreign ? String(tx.actualAmount) : formatAmount(tx.actualAmount));

/**
 * 現金盤點：輸入錢包裡實際的金額，先預覽帳上餘額和差額（dryRun），按「記入」才寫入。
 * 差額記成「未記錄的現金支出」，計入月支出；差額為 0 時不用記入。
 * 修改盤點時帶入原本的實際金額和盤點日，帳上餘額不算這筆盤點自己；差額重算成 0 時，記入會刪掉這筆盤點。
 * 盤點要即時算帳上餘額，所以修改和刪除都直接呼叫 API，不排進 outbox。
 */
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

  // 外幣現金比的是原幣，可以有兩位小數；差額依換匯成本換算成台幣。
  const foreign = account !== null && account.currency !== HOME_CURRENCY;
  const actual = parseCashAmount(amount, foreign ? 2 : 0);
  const key = `${account?.id}|${editing?.id}|${actual}|${date}`;

  // 停止輸入 300ms 後預覽；比較慢回來的舊預覽不蓋掉新的。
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

  // 金額改了、預覽還沒回來時，仍顯示上一次的數字，面板不會跳動；但不能記入。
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
        // 新增時差額是 0 不用記入；修改時差額是 0 要記入，才會刪掉原本那筆盤點。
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
      {/* 預覽卡片和說明是一組：和欄位之間 20px，組內 8px。 */}
      <div className="mt-2 flex flex-col gap-2">
        <PaperCard>
          {/* 主數字是未記錄的現金支出（要記入的金額），帳上餘額退一級用 muted-foreground。
              兩欄字級不同，對齊基線；flex-wrap 才能用 content-center 在 44px 裡垂直置中。 */}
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
              {/* 外幣現金記入的是依換匯成本換算的台幣。 */}
              <dd className={`text-base tabular-nums ${displayed && displayed.difference !== 0 ? "text-expense" : ""}`}>
                {displayed && displayed.homeDifference !== null ? formatBalance(displayed.homeDifference) : "—"}
              </dd>
            </div>
          </dl>
        </PaperCard>
        {/* 固定一行的高度：說明換成錯誤時面板不會變高。 */}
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
          {/* 刪除和上面的預覽是不同的組，隔 20px；白紙底、destructive 字，和封存帳戶的按鈕一樣。 */}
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
