import { RiAddLine, RiArrowLeftSLine, RiArrowRightSLine, RiBankLine, RiWallet3Line } from "@remixicon/react";
import { type FormEvent, type ReactNode, useCallback, useEffect, useState } from "react";
import { toast } from "sonner";
import type { Navigate } from "../App";
import { cashCountHint, formatBalance, parseCashAmount, parseOpeningAmount } from "../accounts";
import {
  type AccountBalance, countCash, createPaymentAccount, fetchBalances, setOpeningBalance, updatePaymentAccount,
} from "../api";
import { formatDate, today } from "../dates";
import { sync } from "../offline";
import { methodRule } from "../../../worker/src/payment";
import { ChoiceToggle, PaperCard, PaperInput, Sheet, SheetAction } from "@/components/paper";
import { Button } from "@/components/ui/button";
import { ToggleGroup } from "@/components/ui/toggle-group";

/** 付款帳戶的圖示：現金帳戶是錢包，銀行帳戶是銀行。底色是米色，和小類的彩色圖示分得出來。 */
function AccountIcon({ isCash }: { isCash: boolean }) {
  const Icon = isCash ? RiWallet3Line : RiBankLine;
  return (
    <span className="grid size-10 flex-none place-items-center rounded-full bg-secondary text-muted-foreground">
      <Icon size={22} />
    </span>
  );
}

/** 帳戶列：圖示、名稱、期初餘額，右邊是餘額。整列是點擊區，點了打開帳戶設定。 */
function AccountRow({ account, onOpen }: { account: AccountBalance; onOpen: () => void }) {
  const opening = account.openingBalance;
  return (
    <li className="border-b last:border-b-0">
      <button
        type="button"
        className="-mx-4 flex w-[calc(100%+2rem)] items-center gap-3 px-4 py-3 text-left active:bg-muted"
        onClick={onOpen}
      >
        <AccountIcon isCash={account.isCash} />
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="truncate">{account.name}</span>
          <span className="truncate text-xs text-muted-foreground">
            {opening
              ? `期初 ${formatBalance(opening.amount)}・${formatDate(opening.date)}`
              : "還沒設定期初餘額"}
          </span>
        </span>
        <span className="tabular-nums">{formatBalance(account.balance)}</span>
        <RiArrowRightSLine className="size-5 flex-none text-muted-foreground" />
      </button>
    </li>
  );
}

/** 面板裡的一個欄位：14px 的標籤在上，輸入框在下。 */
function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="flex flex-col gap-1.5">
      <span className="text-sm text-muted-foreground">{label}</span>
      {children}
    </label>
  );
}

/**
 * 面板的送出：成功時提示、重新載入帳戶並關掉面板；失敗時提示錯誤，也重新載入，
 * 改名成功但期初餘額失敗時，畫面上的名稱才會是新的。
 */
function useSubmit(onSaved: () => void, onClose: () => void) {
  const [busy, setBusy] = useState(false);
  const run = async (work: () => Promise<string>) => {
    setBusy(true);
    try {
      toast(await work());
      onClose();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setBusy(false);
      onSaved();
    }
  };
  return [busy, run] as const;
}

/** 新增付款帳戶：名稱、銀行或現金。 */
function NewAccountSheet({ open, onClose, onSaved }: { open: boolean; onClose: () => void; onSaved: () => void }) {
  const [name, setName] = useState("");
  const [isCash, setIsCash] = useState(false);
  const [busy, run] = useSubmit(onSaved, onClose);

  useEffect(() => {
    if (!open) return;
    setName("");
    setIsCash(false);
  }, [open]);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    void run(async () => `新增了「${(await createPaymentAccount({ name, isCash })).name}」`);
  };

  return (
    <Sheet
      open={open}
      onClose={onClose}
      title="新增付款帳戶"
      action={<SheetAction type="submit" form="new-account" disabled={busy || name.trim() === ""}>新增</SheetAction>}
    >
      <form id="new-account" className="flex flex-col gap-3" onSubmit={submit}>
        <Field label="名稱">
          <PaperInput value={name} onChange={(e) => setName(e.target.value)} placeholder="例如：台新 Richart" maxLength={30} />
        </Field>
        <div className="flex flex-col gap-1.5">
          <span className="text-sm text-muted-foreground">種類</span>
          <ToggleGroup
            spacing={1.5}
            aria-label="種類"
            value={[isCash ? "cash" : "bank"]}
            onValueChange={(v) => v.length > 0 && setIsCash(v[0] === "cash")}
          >
            <ChoiceToggle value="bank" on={!isCash} tall>銀行帳戶</ChoiceToggle>
            <ChoiceToggle value="cash" on={isCash} tall>現金</ChoiceToggle>
          </ToggleGroup>
          {/* 兩種的說明都是一行，切換時面板高度不變。 */}
          <span className="text-xs text-muted-foreground">{methodRule(isCash)}</span>
        </div>
      </form>
    </Sheet>
  );
}

/** 白紙底、44px 高的面板按鈕（盤點現金、封存）。 */
const SHEET_BUTTON = "h-11 rounded-[12px] bg-card text-sm font-normal hover:bg-card";

/** 能做現金盤點的帳戶：沒有封存的台幣現金帳戶（外幣現金的盤點在 #14 做）。 */
const canCountCash = (account: AccountBalance | null) =>
  account !== null && account.isCash && account.currency === "TWD" && !account.archived;

/** 帳戶設定：改名、期初餘額和切換日、封存；台幣現金帳戶還能打開現金盤點。 */
function AccountSheet({ account, onClose, onSaved, onCountCash }: {
  account: AccountBalance | null;
  onClose: () => void;
  onSaved: () => void;
  onCountCash: () => void;
}) {
  const [name, setName] = useState("");
  const [amount, setAmount] = useState("");
  const [date, setDate] = useState(today());
  const [busy, run] = useSubmit(onSaved, onClose);

  useEffect(() => {
    if (!account) return;
    setName(account.name);
    setAmount(account.openingBalance ? account.openingBalance.amount.toLocaleString() : "");
    setDate(account.openingBalance?.date ?? today());
  }, [account]);

  const parsedAmount = parseOpeningAmount(amount);
  // 期初餘額可以不填；填了就必須是整數。
  const amountProblem = amount.trim() !== "" && parsedAmount === null ? "期初餘額必須是整數" : null;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!account || amountProblem) return;
    const trimmed = name.trim();
    const opening = account.openingBalance;
    const openingChanged = parsedAmount !== null && (parsedAmount !== opening?.amount || date !== opening?.date);
    void run(async () => {
      if (trimmed !== account.name) await updatePaymentAccount(account.id, { name: trimmed });
      if (openingChanged) await setOpeningBalance(account.id, parsedAmount, date);
      return "已儲存";
    });
  };

  const toggleArchived = () => {
    if (!account) return;
    const archived = !account.archived;
    void run(async () => {
      await updatePaymentAccount(account.id, { archived });
      return archived ? `封存了「${account.name}」` : `「${account.name}」取消封存`;
    });
  };

  return (
    <Sheet
      open={account !== null}
      onClose={onClose}
      title="帳戶設定"
      action={
        <SheetAction type="submit" form="account-settings" disabled={busy || name.trim() === "" || amountProblem !== null}>
          儲存
        </SheetAction>
      }
    >
      <form id="account-settings" className="flex flex-col gap-3" onSubmit={submit}>
        <Field label="名稱">
          <PaperInput value={name} onChange={(e) => setName(e.target.value)} maxLength={30} />
        </Field>
        <div className="flex gap-3">
          <Field label="期初餘額">
            <PaperInput
              value={amount}
              onChange={(e) => setAmount(e.target.value)}
              inputMode="numeric"
              placeholder="0"
              aria-invalid={amountProblem !== null}
              className="tabular-nums"
            />
          </Field>
          <Field label="切換日">
            <PaperInput type="date" value={date} onChange={(e) => e.target.value && setDate(e.target.value)} />
          </Field>
        </div>
        {/* 固定一行的高度：出現錯誤時面板不會變高。 */}
        <p className={`h-4 text-xs leading-4 ${amountProblem ? "text-destructive" : "text-muted-foreground"}`}>
          {amountProblem ?? "切換日當天的起始餘額，取自前一期月對帳單的期末餘額"}
        </p>
      </form>
      {/* 欄位、盤點現金、封存各是一組：組和組之間 20px，封存和它的說明之間 8px。 */}
      {canCountCash(account) && (
        <Button variant="ghost" disabled={busy} className={`mt-2 ${SHEET_BUTTON}`} onClick={onCountCash}>
          盤點現金
        </Button>
      )}
      <div className="mt-2 flex flex-col gap-2">
        <Button
          variant="ghost"
          disabled={busy}
          className={`${SHEET_BUTTON} ${account?.archived ? "" : "text-destructive"}`}
          onClick={toggleArchived}
        >
          {account?.archived ? "取消封存" : "封存這個帳戶"}
        </Button>
        <p className="text-xs text-muted-foreground">
          {account?.archived ? "取消封存後，記帳頁又可以選這個帳戶" : "封存後記帳頁不能再選這個帳戶，舊交易照常顯示"}
        </p>
      </div>
    </Sheet>
  );
}

type CashPreview = { key: string; bookBalance: number; difference: number };

/**
 * 現金盤點：輸入錢包裡實際的金額，先預覽帳上餘額和差額（dryRun），按「記入」才寫入。
 * 差額記成「未記錄的現金支出」，計入月支出；差額為 0 時不用記入。
 */
function CashCountSheet({ account, onClose, onSaved }: {
  account: AccountBalance | null;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [amount, setAmount] = useState("");
  const [date, setDate] = useState(today());
  const [preview, setPreview] = useState<CashPreview | null>(null);
  const [previewError, setPreviewError] = useState<string | null>(null);
  const [busy, run] = useSubmit(onSaved, onClose);

  useEffect(() => {
    if (!account) return;
    setAmount("");
    setDate(today());
    setPreview(null);
  }, [account]);

  const actual = parseCashAmount(amount);
  const key = `${account?.id}|${actual}|${date}`;

  // 停止輸入 300ms 後預覽；比較慢回來的舊預覽不蓋掉新的。
  useEffect(() => {
    setPreviewError(null);
    if (!account || actual === null) return;
    let stale = false;
    const timer = setTimeout(() => {
      countCash(account.id, actual, date, true)
        .then((r) => !stale && setPreview({ key, bookBalance: r.bookBalance, difference: r.difference }))
        .catch((err: Error) => !stale && setPreviewError(err.message));
    }, 300);
    return () => {
      stale = true;
      clearTimeout(timer);
    };
  }, [account, actual, date, key]);

  // 金額改了、預覽還沒回來時，仍顯示上一次的數字，面板不會跳動；但不能記入。
  const fresh = preview?.key === key ? preview : null;
  const amountProblem = amount.trim() !== "" && actual === null ? "實際金額必須是大於等於 0 的整數" : null;
  const problem = amountProblem ?? previewError;
  const displayed = actual === null ? null : preview;

  const submit = () => {
    if (!account || actual === null || !fresh) return;
    void run(async () => {
      const { difference } = await countCash(account.id, actual, date, false);
      return difference === 0 ? "錢包和帳上一樣，沒有記入" : `記下 ${formatBalance(difference)} 元的未記錄的現金支出`;
    });
  };

  return (
    <Sheet
      open={account !== null}
      onClose={onClose}
      title={`盤點${account?.name ?? "現金"}`}
      action={
        fresh?.difference === 0 ? (
          <SheetAction onClick={onClose}>完成</SheetAction>
        ) : (
          <SheetAction onClick={submit} disabled={busy || !fresh}>記入</SheetAction>
        )
      }
    >
      <div className="flex gap-3">
        <Field label="錢包裡的現金">
          <PaperInput
            value={amount}
            onChange={(e) => setAmount(e.target.value)}
            inputMode="numeric"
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
                {displayed ? formatBalance(displayed.bookBalance) : "—"}
              </dd>
            </div>
            <div className="flex h-11 flex-wrap content-center items-baseline justify-between">
              <dt className="text-sm text-muted-foreground">未記錄的現金支出</dt>
              <dd className={`text-base tabular-nums ${displayed && displayed.difference !== 0 ? "text-expense" : ""}`}>
                {displayed ? formatBalance(displayed.difference) : "—"}
              </dd>
            </div>
          </dl>
        </PaperCard>
        {/* 固定一行的高度：說明換成錯誤時面板不會變高。 */}
        <p className={`h-4 truncate text-xs leading-4 ${problem ? "text-destructive" : "text-muted-foreground"}`}>
          {problem ?? cashCountHint(displayed ? displayed.difference : null)}
        </p>
      </div>
    </Sheet>
  );
}

export function AccountsPage({ navigate }: { navigate: Navigate }) {
  const [accounts, setAccounts] = useState<AccountBalance[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState<AccountBalance | null>(null);
  const [counting, setCounting] = useState<AccountBalance | null>(null);

  // 先顯示上次載入過的快取（離線時也看得到），再向 API 更新。
  const load = useCallback(() => {
    setError(null);
    sync
      .cached("accounts", fetchBalances, (body) => setAccounts(body.accounts))
      .catch((err: Error) => setError(err.message));
  }, []);
  useEffect(load, [load]);

  const active = accounts?.filter((a) => !a.archived) ?? [];
  const archived = accounts?.filter((a) => a.archived) ?? [];

  return (
    <main className="page flex flex-col gap-4 pb-[calc(24px+env(safe-area-inset-bottom))]">
      <header className="flex h-14 items-center gap-1 border-b-2 border-foreground">
        <Button variant="ghost" size="icon" className="-ml-2 size-11" aria-label="返回" onClick={() => navigate("/")}>
          <RiArrowLeftSLine className="size-6.5" />
        </Button>
        <h1 className="flex-1 text-center text-[22px] leading-7 font-semibold">帳戶</h1>
        <Button variant="ghost" size="icon" className="-mr-2 size-11" aria-label="新增付款帳戶" onClick={() => setAdding(true)}>
          <RiAddLine className="size-6.5" />
        </Button>
      </header>

      {error && <p className="text-sm text-destructive">{error}</p>}

      {active.length > 0 && (
        <PaperCard>
          <ul>
            {active.map((a) => <AccountRow key={a.id} account={a} onOpen={() => setEditing(a)} />)}
          </ul>
        </PaperCard>
      )}

      {archived.length > 0 && (
        <section className="flex flex-col gap-2">
          <h2 className="px-1 text-sm text-muted-foreground">已封存</h2>
          <PaperCard>
            <ul>
              {archived.map((a) => <AccountRow key={a.id} account={a} onOpen={() => setEditing(a)} />)}
            </ul>
          </PaperCard>
        </section>
      )}

      <NewAccountSheet open={adding} onClose={() => setAdding(false)} onSaved={load} />
      <AccountSheet
        account={editing}
        onClose={() => setEditing(null)}
        onSaved={load}
        onCountCash={() => {
          setCounting(editing);
          setEditing(null);
        }}
      />
      <CashCountSheet account={counting} onClose={() => setCounting(null)} onSaved={load} />
    </main>
  );
}
