import { RiAddLine, RiArrowLeftSLine, RiArrowRightSLine, RiBankLine, RiWallet3Line } from "@remixicon/react";
import { type FormEvent, type ReactNode, useCallback, useEffect, useState } from "react";
import { toast } from "sonner";
import type { Navigate } from "../App";
import { formatBalance, parseOpeningAmount } from "../accounts";
import {
  type AccountBalance, createPaymentAccount, fetchBalances, setOpeningBalance, updatePaymentAccount,
} from "../api";
import { formatDate, today } from "../dates";
import { sync } from "../offline";
import { ChoiceToggle, PaperCard, PaperInput, Sheet } from "@/components/paper";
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
              ? `期初 ${formatBalance(opening.amount, account.currency)}・${formatDate(opening.date)}`
              : "還沒設定期初餘額"}
          </span>
        </span>
        <span className="tabular-nums">{formatBalance(account.balance, account.currency)}</span>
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

/** 面板標題列右邊的送出按鈕：墨水色的字，不是實心（實心只給頁面上唯一的主要動作）。 */
function SubmitButton({ form, busy, children }: { form: string; busy: boolean; children: ReactNode }) {
  return (
    <Button
      type="submit"
      form={form}
      variant="ghost"
      disabled={busy}
      className="h-11 rounded-[12px] px-3 text-sm font-semibold text-primary"
    >
      {children}
    </Button>
  );
}

/** 新增付款帳戶：名稱、銀行或現金、幣別。 */
function NewAccountSheet({ open, onClose, onSaved }: { open: boolean; onClose: () => void; onSaved: () => void }) {
  const [name, setName] = useState("");
  const [isCash, setIsCash] = useState(false);
  const [currency, setCurrency] = useState("TWD");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!open) return;
    setName("");
    setIsCash(false);
    setCurrency("TWD");
  }, [open]);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const account = await createPaymentAccount({ name, isCash, currency: currency.trim().toUpperCase() });
      toast(`新增了「${account.name}」`);
      onSaved();
      onClose();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Sheet
      open={open}
      onClose={onClose}
      title="新增付款帳戶"
      action={<SubmitButton form="new-account" busy={busy || name.trim() === ""}>新增</SubmitButton>}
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
          <span className="text-xs text-muted-foreground">
            {isCash ? "現金帳戶只能用現金付款" : "銀行帳戶只能刷卡或轉帳"}
          </span>
        </div>
        <Field label="幣別">
          <PaperInput value={currency} onChange={(e) => setCurrency(e.target.value)} maxLength={3} autoCapitalize="characters" />
        </Field>
      </form>
    </Sheet>
  );
}

/** 帳戶設定：改名、期初餘額和切換日、封存。 */
function AccountSheet({ account, onClose, onSaved }: {
  account: AccountBalance | null;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [name, setName] = useState("");
  const [amount, setAmount] = useState("");
  const [date, setDate] = useState(today());
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!account) return;
    setName(account.name);
    setAmount(account.openingBalance ? account.openingBalance.amount.toLocaleString() : "");
    setDate(account.openingBalance?.date ?? today());
  }, [account]);

  const parsedAmount = parseOpeningAmount(amount);
  // 期初餘額可以不填；填了就必須是整數。
  const amountProblem = amount.trim() !== "" && parsedAmount === null ? "期初餘額必須是整數" : null;

  const run = async (work: () => Promise<unknown>, message: string) => {
    setBusy(true);
    try {
      await work();
      toast(message);
      onSaved();
      onClose();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!account || amountProblem) return;
    const trimmed = name.trim();
    const opening = account.openingBalance;
    const renamed = trimmed !== account.name;
    const openingChanged = parsedAmount !== null && (parsedAmount !== opening?.amount || date !== opening?.date);
    void run(async () => {
      if (renamed) await updatePaymentAccount(account.id, { name: trimmed });
      if (openingChanged) await setOpeningBalance(account.id, parsedAmount, date);
    }, "已儲存");
  };

  const toggleArchived = () => {
    if (!account) return;
    const archived = !account.archived;
    void run(
      () => updatePaymentAccount(account.id, { archived }),
      archived ? `封存了「${account.name}」` : `「${account.name}」取消封存`,
    );
  };

  return (
    <Sheet
      open={account !== null}
      onClose={onClose}
      title="帳戶設定"
      action={<SubmitButton form="account-settings" busy={busy || name.trim() === "" || amountProblem !== null}>儲存</SubmitButton>}
    >
      <form id="account-settings" className="flex flex-col gap-3" onSubmit={submit}>
        <Field label="名稱">
          <PaperInput value={name} onChange={(e) => setName(e.target.value)} maxLength={30} />
        </Field>
        <div className="flex gap-3">
          <Field label={`期初餘額${account && account.currency !== "TWD" ? `（${account.currency}）` : ""}`}>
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
      <Button
        variant="ghost"
        disabled={busy}
        className={`h-11 rounded-[12px] bg-card text-sm font-normal hover:bg-card ${account?.archived ? "" : "text-destructive"}`}
        onClick={toggleArchived}
      >
        {account?.archived ? "取消封存" : "封存這個帳戶"}
      </Button>
      <p className="text-xs text-muted-foreground">
        {account?.archived ? "取消封存後，記帳頁又可以選這個帳戶" : "封存後記帳頁不能再選這個帳戶，舊交易照常顯示"}
      </p>
    </Sheet>
  );
}

export function AccountsPage({ navigate }: { navigate: Navigate }) {
  const [accounts, setAccounts] = useState<AccountBalance[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState<AccountBalance | null>(null);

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
      <AccountSheet account={editing} onClose={() => setEditing(null)} onSaved={load} />
    </main>
  );
}
