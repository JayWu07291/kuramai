import { RiAddLine, RiArrowLeftSLine, RiArrowRightSLine, RiBankLine, RiWallet3Line } from "@remixicon/react";
import { type FormEvent, type ReactNode, useCallback, useEffect, useState } from "react";
import { toast } from "sonner";
import type { Navigate } from "../App";
import {
  cashCountHint, foreignDetail, formatBalance, formatForeign, parseCashAmount, parseForeignAmount, parseOpeningAmount,
} from "../accounts";
import {
  type AccountBalance, countCash, createPaymentAccount, fetchBalances, setOpeningBalance, updatePaymentAccount,
} from "../api";
import { formatDate, today } from "../dates";
import { sync } from "../offline";
import { CURRENCIES, type Currency, HOME_CURRENCY } from "../../../worker/src/currency";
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

/**
 * 帳戶列：圖示、名稱、期初餘額，右邊是餘額。整列是點擊區，點了打開帳戶設定。
 * 外幣帳戶的右邊是原幣餘額，下面一行 12px 的台幣成本；左邊第二行換成換匯成本（期初餘額在帳戶設定裡看）。
 */
function AccountRow({ account, onOpen }: { account: AccountBalance; onOpen: () => void }) {
  const opening = account.openingBalance;
  const { foreign } = account;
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
          <span className="truncate text-xs text-muted-foreground tabular-nums">
            {foreign
              ? foreignDetail(foreign, account.balance)
              : opening
                ? `期初 ${formatBalance(opening.amount)}・${formatDate(opening.date)}`
                : "還沒設定期初餘額"}
          </span>
        </span>
        {foreign ? (
          <span className="flex flex-none flex-col items-end tabular-nums">
            <span>{formatForeign(account.currency, foreign.amount)}</span>
            <span className="text-xs text-muted-foreground">台幣成本 {formatBalance(account.balance)}</span>
          </span>
        ) : (
          <span className="tabular-nums">{formatBalance(account.balance)}</span>
        )}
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

/** 新增付款帳戶：名稱、銀行或現金、幣別。外幣帳戶只能是現金帳戶，幣別建立後不能改。 */
function NewAccountSheet({ open, onClose, onSaved }: { open: boolean; onClose: () => void; onSaved: () => void }) {
  const [name, setName] = useState("");
  const [isCash, setIsCash] = useState(false);
  const [currency, setCurrency] = useState<Currency>(HOME_CURRENCY);
  const [busy, run] = useSubmit(onSaved, onClose);

  useEffect(() => {
    if (!open) return;
    setName("");
    setIsCash(false);
    setCurrency(HOME_CURRENCY);
  }, [open]);

  // 銀行帳戶只能是台幣；換回銀行帳戶時幣別跟著換回台幣。
  const chosen = isCash ? currency : HOME_CURRENCY;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    void run(async () => `新增了「${(await createPaymentAccount({ name, isCash, currency: chosen })).name}」`);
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
        {/* 幣別一直都在，切換種類時面板高度不變；銀行帳戶時外幣變灰。 */}
        <div className="flex flex-col gap-1.5">
          <span className="text-sm text-muted-foreground">幣別</span>
          <ToggleGroup
            spacing={1.5}
            className="w-full flex-wrap"
            aria-label="幣別"
            value={[chosen]}
            onValueChange={(v) => v.length > 0 && setCurrency(v[0] as Currency)}
          >
            {CURRENCIES.map((c) => (
              <ChoiceToggle key={c.code} value={c.code} on={c.code === chosen} disabled={!isCash && c.code !== HOME_CURRENCY} tall>
                {c.code}
              </ChoiceToggle>
            ))}
          </ToggleGroup>
          <span className="text-xs text-muted-foreground">
            {isCash ? "幣別建立後不能修改；外幣現金依換匯成本換算台幣" : "銀行帳戶只能是台幣"}
          </span>
        </div>
      </form>
    </Sheet>
  );
}

/** 白紙底、44px 高的面板按鈕（盤點現金、封存）。 */
const SHEET_BUTTON = "h-11 rounded-[12px] bg-card text-sm font-normal hover:bg-card";

/** 能做現金盤點的帳戶：沒有封存的現金帳戶，外幣現金也可以。 */
const canCountCash = (account: AccountBalance | null) => account !== null && account.isCash && !account.archived;

/**
 * 帳戶設定的期初餘額欄位的問題；沒問題時是 null。期初餘額可以不填，填了台幣就必須是整數；
 * 外幣帳戶的原幣金額和台幣成本要一起填，原幣金額最多兩位小數、不能是負數。
 */
function openingProblem(foreign: boolean, amount: string, orig: string): string | null {
  if (amount.trim() !== "" && parseOpeningAmount(amount) === null) return foreign ? "台幣成本必須是整數" : "期初餘額必須是整數";
  if (!foreign) return null;
  if (orig.trim() !== "" && parseForeignAmount(orig) === null) return "原幣金額最多兩位小數，不能是負數";
  if ((amount.trim() === "") !== (orig.trim() === "")) return "原幣金額和台幣成本要一起填";
  return null;
}

/** 帳戶設定：改名、期初餘額和切換日、封存；現金帳戶還能打開現金盤點。 */
function AccountSheet({ account, onClose, onSaved, onCountCash }: {
  account: AccountBalance | null;
  onClose: () => void;
  onSaved: () => void;
  onCountCash: () => void;
}) {
  const [name, setName] = useState("");
  const [amount, setAmount] = useState("");
  /** 外幣帳戶期初的原幣金額；amount 是它的台幣成本。 */
  const [orig, setOrig] = useState("");
  const [date, setDate] = useState(today());
  const [busy, run] = useSubmit(onSaved, onClose);
  const foreign = account !== null && account.currency !== HOME_CURRENCY;

  useEffect(() => {
    if (!account) return;
    setName(account.name);
    setAmount(account.openingBalance ? account.openingBalance.amount.toLocaleString() : "");
    setOrig(account.openingBalance?.origAmount != null ? account.openingBalance.origAmount.toLocaleString("en-US") : "");
    setDate(account.openingBalance?.date ?? today());
  }, [account]);

  const parsedAmount = parseOpeningAmount(amount);
  const parsedOrig = foreign ? parseForeignAmount(orig) : null;
  const amountProblem = openingProblem(foreign, amount, orig);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!account || amountProblem) return;
    const trimmed = name.trim();
    const opening = account.openingBalance;
    const openingChanged =
      parsedAmount !== null &&
      (parsedAmount !== opening?.amount || date !== opening?.date || (foreign && parsedOrig !== opening?.origAmount));
    void run(async () => {
      if (trimmed !== account.name) await updatePaymentAccount(account.id, { name: trimmed });
      if (openingChanged) await setOpeningBalance(account.id, parsedAmount, date, foreign ? parsedOrig : null);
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
        {/* 外幣帳戶的期初餘額同時給原幣金額和台幣成本，切換日放到下一排。 */}
        <div className="flex gap-3">
          {foreign && (
            <Field label={`期初 ${account.currency}`}>
              <PaperInput
                value={orig}
                onChange={(e) => setOrig(e.target.value)}
                inputMode="decimal"
                placeholder="0"
                aria-invalid={amountProblem !== null}
                className="tabular-nums"
              />
            </Field>
          )}
          <Field label={foreign ? "台幣成本" : "期初餘額"}>
            <PaperInput
              value={amount}
              onChange={(e) => setAmount(e.target.value)}
              inputMode="numeric"
              placeholder="0"
              aria-invalid={amountProblem !== null}
              className="tabular-nums"
            />
          </Field>
          {!foreign && (
            <Field label="切換日">
              <PaperInput type="date" value={date} onChange={(e) => e.target.value && setDate(e.target.value)} />
            </Field>
          )}
        </div>
        {foreign && (
          <div className="flex gap-3">
            <Field label="切換日">
              <PaperInput type="date" value={date} onChange={(e) => e.target.value && setDate(e.target.value)} />
            </Field>
            {/* 和上一排對齊，切換日只佔一半寬。 */}
            <span className="flex-1" aria-hidden />
          </div>
        )}
        {/* 固定一行的高度：出現錯誤時面板不會變高。 */}
        <p className={`h-4 truncate text-xs leading-4 ${amountProblem ? "text-destructive" : "text-muted-foreground"}`}>
          {amountProblem ??
            (foreign ? "切換日當天錢包裡的外幣，和換到它們花的台幣" : "切換日當天的起始餘額，取自前一期月對帳單的期末餘額")}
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

type CashPreview = { key: string; bookBalance: number; difference: number; homeDifference: number | null };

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

  // 外幣現金比的是原幣，可以有兩位小數；差額依換匯成本換算成台幣。
  const foreign = account !== null && account.currency !== HOME_CURRENCY;
  const actual = parseCashAmount(amount, foreign ? 2 : 0);
  const key = `${account?.id}|${actual}|${date}`;

  // 停止輸入 300ms 後預覽；比較慢回來的舊預覽不蓋掉新的。
  useEffect(() => {
    setPreviewError(null);
    if (!account || actual === null) return;
    let stale = false;
    const timer = setTimeout(() => {
      countCash(account.id, actual, date, true)
        .then((r) => !stale && setPreview({ key, bookBalance: r.bookBalance, difference: r.difference, homeDifference: r.homeDifference }))
        .catch((err: Error) => !stale && setPreviewError(err.message));
    }, 300);
    return () => {
      stale = true;
      clearTimeout(timer);
    };
  }, [account, actual, date, key]);

  // 金額改了、預覽還沒回來時，仍顯示上一次的數字，面板不會跳動；但不能記入。
  const fresh = preview?.key === key ? preview : null;
  const amountProblem =
    amount.trim() !== "" && actual === null ? (foreign ? "實際金額最多兩位小數，不能是負數" : "實際金額必須是大於等於 0 的整數") : null;
  const problem = amountProblem ?? previewError;
  const displayed = actual === null ? null : preview;

  const submit = () => {
    if (!account || actual === null || !fresh) return;
    void run(async () => {
      const { difference, homeDifference } = await countCash(account.id, actual, date, false);
      if (difference === 0) return "錢包和帳上一樣，沒有記入";
      return homeDifference === null
        ? "記下了差額，台幣金額之後補上"
        : `記下 ${formatBalance(homeDifference)} 元的未記錄的現金支出`;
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
            )}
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
