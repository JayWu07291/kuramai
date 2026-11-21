import {
  RiAddLine, RiArrowLeftSLine, RiArrowRightSLine, RiBankCardLine, RiCheckLine, RiDeleteBack2Line, RiDeleteBinLine, RiPriceTag3Line,
  RiStickyNoteLine, RiWallet3Line,
} from "@remixicon/react";
import { zhTW } from "date-fns/locale";
import { type ComponentProps, type FormEvent, useEffect, useReducer, useState } from "react";
import { cn } from "cn";
import type { Navigate } from "../App";
import {
  type Bootstrap, type Category, type CategoryKind, createTag, type Currency, deviceSource, fetchBootstrap, fetchFxCost, fetchFxRate,
  fetchSuggestions, type ItemSuggestion, type Kind, type ManagedCategory, type PaymentAccount, setItemHidden, type Suggestions, type Tag,
  type Transaction,
} from "../api";
import { type CalcKey, hasOperator, OPERATORS } from "../calculator";
import { formatDay, parseDate, toDateString, today } from "../dates";
import {
  type Draft, type DraftAction, type Payment, reduceDraft, startEditing, startNew, submissionOf, type Transfer, viewOf,
} from "../entry-draft";
import { CategoryIcon, TransferIcon } from "../icons";
import { loadTransaction, sync } from "../offline";
import { CURRENCIES } from "../../../worker/src/currency";
import type { CurrencyLock } from "../../../worker/src/entry-rules";
import { allowedMethods, methodRule, PAYMENT_METHOD_LABELS, PAYMENT_METHODS, type PaymentMethod } from "../../../worker/src/payment";
import { CategorySheet } from "@/components/category-sheet";
import { DeleteDialog } from "@/components/delete-dialog";
import { ChoiceToggle, PaperInput, Sheet, TOP_CORNERS } from "@/components/paper";
import { SquircleRing, useSquircle } from "@/components/squircle";
import { Button } from "@/components/ui/button";
import { Calendar, CalendarDayButton } from "@/components/ui/calendar";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";

const KEYS: CalcKey[] = [
  "7", "8", "9", "÷", "AC",
  "4", "5", "6", "×", "back",
  "1", "2", "3", "+",
  "00", "0", ".", "−",
];
const INK_KEYS: CalcKey[] = [...OPERATORS, "AC", "back"];
const KINDS: [Kind, string][] = [["expense", "支出"], ["income", "收入"], ["transfer", "轉帳"]];

const groupsOf = (bootstrap: Bootstrap, kind: CategoryKind) =>
  kind === "income" ? bootstrap.incomeGroups : bootstrap.expenseGroups;

type OpenSheet = null | "payment" | "tags" | "note" | "date" | "items" | "category" | "currency";

function Key({ className, ...props }: ComponentProps<typeof Button>) {
  const sq = useSquircle<HTMLButtonElement>(14);
  return <Button ref={sq.ref} style={sq.style} className={cn("h-full rounded-[14px]", className)} {...props} />;
}

function Chip({ on, className, children, ...props }: ComponentProps<typeof Button> & { on?: boolean }) {
  const sq = useSquircle<HTMLButtonElement>(12);
  return (
    <Button
      ref={sq.ref}
      style={sq.style}
      variant="ghost"
      className={cn(
        "relative h-8 shrink-0 gap-1.5 rounded-[12px] bg-card px-3 text-sm font-normal hover:bg-card active:not-aria-[haspopup]:translate-y-0",
        on && "bg-accent font-semibold text-primary hover:bg-accent",
        className,
      )}
      {...props}
    >
      {children}
      {on && <SquircleRing shape={sq.shape} width={1.5} className="text-primary" />}
    </Button>
  );
}

function DayCell({ children, ...props }: ComponentProps<typeof CalendarDayButton>) {
  const sq = useSquircle<HTMLButtonElement>(12);
  return (
    <CalendarDayButton {...props} ref={sq.ref} style={{ ...props.style, ...sq.style }}>
      {children}
      {props.modifiers.selected && <SquircleRing shape={sq.shape} width={1.5} className="text-primary" />}
    </CalendarDayButton>
  );
}

function CategoryCell({ category, selected }: { category: Category; selected: boolean }) {
  const sq = useSquircle<HTMLButtonElement>(18);
  return (
    <ToggleGroupItem
      ref={sq.ref}
      style={sq.style}
      value={String(category.id)}
      className="relative h-auto flex-col gap-1 rounded-[18px] px-0.5 py-2 text-sm font-normal whitespace-normal hover:bg-transparent aria-pressed:bg-card data-pressed:bg-card"
    >
      <CategoryIcon icon={category.icon} color={null} />
      <span>{category.name}</span>
      {selected && <SquircleRing shape={sq.shape} className="text-primary" />}
    </ToggleGroupItem>
  );
}

function AddCategoryCell({ onClick }: { onClick: () => void }) {
  const sq = useSquircle<HTMLButtonElement>(18);
  return (
    <Button
      ref={sq.ref}
      style={sq.style}
      variant="ghost"
      className="h-auto flex-col border-0 gap-1 rounded-[18px] px-0.5 py-2 text-sm font-normal whitespace-normal text-muted-foreground hover:bg-transparent active:bg-muted"
      onClick={onClick}
    >
      <span className="grid size-10 place-items-center rounded-full bg-secondary">
        <RiAddLine className="size-5.5" />
      </span>
      <span>新增小類</span>
    </Button>
  );
}

function AmountBox({ value, caption, estimate, problem, empty, foreign }: {
  value: string;
  caption: string;
  estimate: string;
  problem: string | null;
  empty: boolean;
  foreign: boolean;
}) {
  const compact = foreign || caption !== "" || problem !== null;
  return (
    <output className="flex h-10 min-w-0 flex-1 flex-col items-end justify-center px-2 tabular-nums">
      <span className={cn(compact ? "text-[22px] leading-6" : "text-[28px] leading-10", empty && "text-muted-foreground")}>{value}</span>
      {compact && (
        <span className="flex h-4 max-w-full justify-end gap-1.5 text-xs leading-4 text-muted-foreground">
          <span className="min-w-0 truncate">{caption}</span>
          {estimate && <span className="shrink-0">{estimate}</span>}
          {problem && <span className="shrink-0 text-destructive">{problem}</span>}
        </span>
      )}
    </output>
  );
}

function ExchangeBox({ label, currency, value, expr, problem, empty, active, small = false, onClick }: {
  label: string;
  currency: Currency;
  value: string;
  expr: string;
  problem: string | null;
  empty: boolean;
  active: boolean;
  small?: boolean;
  onClick: () => void;
}) {
  const sq = useSquircle<HTMLButtonElement>(12);
  return (
    <button
      ref={sq.ref}
      style={sq.style}
      type="button"
      aria-pressed={active}
      aria-label={`${label}的金額`}
      className="relative flex h-12 min-w-0 flex-1 flex-col items-end justify-center rounded-[12px] bg-card px-3 tabular-nums"
      onClick={onClick}
    >
      <span className={cn(small ? "text-base" : "text-[22px]", "leading-6", empty && "text-muted-foreground")}>{value}</span>
      <span className="flex h-4 max-w-full justify-end gap-1.5 text-xs leading-4 text-muted-foreground">
        <span className="shrink-0">{label} {currency}</span>
        {hasOperator(expr) && <span className="min-w-0 truncate">{expr}</span>}
        {problem && <span className="shrink-0 text-destructive">{problem}</span>}
      </span>
      {active && <SquircleRing shape={sq.shape} className="text-primary" />}
    </button>
  );
}

function CurrencyButton({ currency, fixed, onClick }: { currency: Currency; fixed: boolean; onClick: () => void }) {
  const sq = useSquircle<HTMLButtonElement>(12);
  return (
    <Button
      ref={sq.ref}
      style={sq.style}
      variant="ghost"
      className="relative h-10 shrink-0 rounded-[12px] bg-card px-2.5 text-sm font-normal tabular-nums hover:bg-card active:bg-muted"
      aria-label={fixed ? `幣別 ${currency}，固定為付款帳戶的幣別` : `幣別 ${currency}`}
      onClick={onClick}
    >
      {currency}
      {fixed && <SquircleRing shape={sq.shape} width={1.5} dashed className="text-muted-foreground" />}
    </Button>
  );
}

function CurrencySheet({ open, onClose, currency, lock, epay, onPick }: {
  open: boolean;
  onClose: () => void;
  currency: Currency;
  lock: CurrencyLock | null;
  epay: boolean;
  onPick: (currency: Currency) => void;
}) {
  const hint = epay ? "電子支付照 App 顯示的實際台幣金額記" : "外幣依交易日匯率估算台幣金額";
  return (
    <Sheet open={open} onClose={onClose} title="幣別">
      <ul className="-mt-3 flex flex-col">
        {CURRENCIES.map((c) => {
          const selected = c.code === currency;
          return (
            <li key={c.code} className="border-b border-rule">
              <button
                type="button"
                disabled={lock !== null && c.code !== lock.currency}
                aria-pressed={selected}
                className={cn(
                  "flex h-12 w-full items-center gap-3 text-left text-base disabled:opacity-35",
                  selected && "font-semibold text-primary",
                )}
                onClick={() => onPick(c.code)}
              >
                <span className="w-10 tabular-nums">{c.code}</span>
                <span className="flex-1">{c.name}</span>
                {selected && <RiCheckLine className="size-5" aria-hidden />}
              </button>
            </li>
          );
        })}
      </ul>
      <p className="h-5 truncate text-sm text-muted-foreground">{lock?.reason ?? hint}</p>
    </Sheet>
  );
}

function TagSheet({ open, onClose, tags, selected, onSelectedChange, onCreated }: {
  open: boolean;
  onClose: () => void;
  tags: Tag[];
  selected: number[];
  onSelectedChange: (ids: number[]) => void;
  onCreated: (tag: Tag) => void;
}) {
  const [name, setName] = useState("");
  const [adding, setAdding] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const add = async (e: FormEvent) => {
    e.preventDefault();
    if (!name.trim() || adding) return;
    setAdding(true);
    setError(null);
    try {
      onCreated(await createTag(name));
      setName("");
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setAdding(false);
    }
  };

  return (
    <Sheet open={open} onClose={onClose} title="標籤">
      <ToggleGroup
        multiple
        spacing={1.5}
        className="w-full flex-wrap"
        value={selected.map(String)}
        onValueChange={(value) => onSelectedChange(value.map(Number))}
      >
        {tags.map((t) => <ChoiceToggle key={t.id} value={String(t.id)} on={selected.includes(t.id)}>#{t.name}</ChoiceToggle>)}
      </ToggleGroup>
      <form className="flex gap-2" onSubmit={add}>
        <PaperInput
          className="flex-1"
          placeholder="新增標籤，例如 旅行-東京"
          aria-label="新增標籤"
          value={name}
          onChange={(e) => setName(e.currentTarget.value)}
        />
        <Button type="submit" variant="ghost" className="h-11 rounded-[12px] px-3 text-sm font-semibold text-primary" disabled={!name.trim() || adding}>
          新增
        </Button>
      </form>
      <p className="h-5 text-sm text-destructive">{error}</p>
    </Sheet>
  );
}

function PaymentSheet({ open, onClose, kind, accounts, payment, onAccount, onMethod }: {
  open: boolean;
  onClose: () => void;
  kind: CategoryKind;
  accounts: PaymentAccount[];
  payment: Payment;
  onAccount: (accountId: number) => void;
  onMethod: (method: PaymentMethod) => void;
}) {
  const account = accounts.find((a) => a.id === payment.accountId);
  const allowed = allowedMethods(account?.isCash ?? false);
  const label = kind === "income" ? "存入帳戶" : "付款帳戶";
  return (
    <Sheet open={open} onClose={onClose} title={kind === "income" ? label : "付款帳戶和方式"}>
      <div className="flex flex-col gap-5">
        <section className="flex flex-col gap-2">
          <h3 className="text-sm text-muted-foreground">{label}</h3>
          <ToggleGroup
            spacing={1.5}
            className="w-full flex-wrap"
            aria-label={label}
            value={[String(payment.accountId)]}
            onValueChange={(value) => value.length > 0 && onAccount(Number(value[0]))}
          >
            {accounts.map((a) => (
              <ChoiceToggle key={a.id} value={String(a.id)} on={a.id === payment.accountId} tall>{a.name}</ChoiceToggle>
            ))}
          </ToggleGroup>
        </section>
        {kind === "expense" && (
          <section className="flex flex-col gap-2">
            <h3 className="text-sm text-muted-foreground">付款方式</h3>
            <ToggleGroup
              spacing={1.5}
              className="w-full flex-wrap"
              aria-label="付款方式"
              value={[payment.method]}
              onValueChange={(value) => value.length > 0 && onMethod(value[0] as PaymentMethod)}
            >
              {PAYMENT_METHODS.map((m) => (
                <ChoiceToggle key={m} value={m} on={m === payment.method} disabled={!allowed.includes(m)} tall>
                  {PAYMENT_METHOD_LABELS[m]}
                </ChoiceToggle>
              ))}
            </ToggleGroup>
            <p className="text-sm text-muted-foreground">{methodRule(account?.isCash ?? false)}</p>
          </section>
        )}
      </div>
    </Sheet>
  );
}

function TransferPicker({ accounts, transfer, onChange }: {
  accounts: PaymentAccount[];
  transfer: Transfer;
  onChange: (transfer: Transfer) => void;
}) {
  const sides = [
    ["fromAccountId", "轉出"],
    ["toAccountId", "轉入"],
  ] as const;
  return (
    <div className="flex flex-1 flex-col gap-5 overflow-y-auto pt-2 pb-2">
      {sides.map(([side, label]) => (
        <section key={side} className="flex flex-col gap-2">
          <h3 className="text-sm text-muted-foreground">{label}</h3>
          <ToggleGroup
            spacing={1.5}
            className="w-full flex-wrap"
            aria-label={`${label}帳戶`}
            value={[String(transfer[side])]}
            onValueChange={(value) => value.length > 0 && onChange({ ...transfer, [side]: Number(value[0]) })}
          >
            {accounts.map((a) => (
              <ChoiceToggle key={a.id} value={String(a.id)} on={a.id === transfer[side]} tall>{a.name}</ChoiceToggle>
            ))}
          </ToggleGroup>
        </section>
      ))}
    </div>
  );
}

function ItemsSheet({ open, onClose, items, selected, onPick, onHiddenChange }: {
  open: boolean;
  onClose: () => void;
  items: ItemSuggestion[];
  selected: string;
  onPick: (s: ItemSuggestion) => void;
  onHiddenChange: (s: ItemSuggestion, hidden: boolean) => void;
}) {
  return (
    <Sheet open={open} onClose={onClose} title="更多品項">
      {items.length === 0 && <p className="py-3 text-sm text-muted-foreground">這個小類還沒有用過的品項</p>}
      <ul className="-mt-3 flex flex-col">
        {items.map((s) => (
          <li key={s.item} className="flex items-center gap-2 border-b border-rule">
            <button
              type="button"
              className={cn(
                "flex h-12 min-w-0 flex-1 items-center justify-between gap-3 text-left text-base",
                s.hidden && "text-muted-foreground",
                s.item === selected && "font-semibold text-primary",
              )}
              onClick={() => onPick(s)}
            >
              <span className="truncate">{s.item}</span>
              <span className="shrink-0 text-sm font-normal text-muted-foreground tabular-nums">
                上次 {s.lastAmount.toLocaleString()}
              </span>
            </button>
            <Button
              variant="ghost"
              className="h-11 shrink-0 rounded-[12px] px-3 text-sm font-normal text-primary"
              onClick={() => onHiddenChange(s, !s.hidden)}
            >
              {s.hidden ? "取消隱藏" : "隱藏"}
            </Button>
          </li>
        ))}
      </ul>
    </Sheet>
  );
}

type PageAction = { type: "start"; draft: Draft } | DraftAction;
const pageReducer = (draft: Draft | null, action: PageAction): Draft | null =>
  action.type === "start" ? action.draft : draft && reduceDraft(draft, action);

export function EntryPage({ navigate, editId }: { navigate: Navigate; editId?: string }) {
  const [draft, dispatch] = useReducer(pageReducer, null);
  const [suggested, setSuggested] = useState<{ categoryId: number; data: Suggestions } | null>(null);
  const [sheet, setSheet] = useState<OpenSheet>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [confirmingDelete, setConfirmingDelete] = useState(false);
  const panel = useSquircle<HTMLElement>(TOP_CORNERS);
  const dateBar = useSquircle<HTMLDivElement>(14);
  const closeSheet = () => setSheet(null);

  useEffect(() => {
    if (editId) {
      const fallback = (history.state as { transaction?: Transaction } | null)?.transaction;
      let latest: Bootstrap | undefined;
      const bootstrapped = new Promise<Bootstrap>((resolve, reject) => {
        sync
          .cached("bootstrap", fetchBootstrap, (b) => {
            latest = b;
            dispatch({ type: "bootstrap", bootstrap: b });
            resolve(b);
          })
          .catch(reject);
      });
      Promise.all([bootstrapped, loadTransaction(editId, fallback)])
        .then(([b, tx]) => {
          if (tx.kind === "cash_count") throw new Error("現金盤點請從首頁點開修改");
          dispatch({ type: "start", draft: startEditing(tx, latest ?? b) });
        })
        .catch((err: Error) => setError(err.message));
      return;
    }
    let initialized = false;
    sync
      .cached("bootstrap", fetchBootstrap, (b) => {
        if (initialized) return dispatch({ type: "bootstrap", bootstrap: b });
        initialized = true;
        dispatch({ type: "start", draft: startNew(b, location.search, today()) });
      })
      .catch((err: Error) => setError(err.message));
  }, [editId]);

  const categoryId = draft?.categoryId ?? null;

  const reloadSuggestions = (id: number, isCurrent: () => boolean = () => true) =>
    sync
      .cached(`suggestions:${id}`, () => fetchSuggestions(id), (data) => isCurrent() && setSuggested({ categoryId: id, data }))
      .catch(() => {});

  useEffect(() => {
    if (categoryId === null) return;
    let current = true;
    void reloadSuggestions(categoryId, () => current);
    return () => {
      current = false;
    };
  }, [categoryId]);

  const view = draft && viewOf(draft);

  const rateCurrency = view?.fxRateRequest?.currency;
  const rateDate = view?.fxRateRequest?.date;
  useEffect(() => {
    if (!rateCurrency || !rateDate) return;
    let current = true;
    const request = { currency: rateCurrency, date: rateDate };
    fetchFxRate(rateCurrency, rateDate)
      .then(({ rate }) => current && dispatch({ type: "fxRate", ...request, rate }))
      .catch(() => current && dispatch({ type: "fxRateFailed", ...request }));
    return () => {
      current = false;
    };
  }, [rateCurrency, rateDate]);

  const costAccount = view?.fxCostRequest?.accountId;
  const costDate = view?.fxCostRequest?.date;
  const costTx = view?.fxCostRequest?.txId;
  useEffect(() => {
    if (costAccount === undefined || !costDate) return;
    let current = true;
    const request = { accountId: costAccount, date: costDate };
    fetchFxCost(costAccount, costDate, costTx)
      .then(({ balance, rate, cost }) => current && dispatch({ type: "fxCost", ...request, cost: { balance, rate, cost } }))
      .catch(() => current && dispatch({ type: "fxCost", ...request, cost: null }));
    return () => {
      current = false;
    };
  }, [costAccount, costDate, costTx]);

  const editing = draft?.editing ?? null;
  const kind = draft?.kind ?? "expense";
  const isTransfer = kind === "transfer";

  const openCategories = () => {
    const params = new URLSearchParams(location.search);
    params.set("kind", kind);
    history.replaceState(history.state, "", `${location.pathname}?${params}`);
    navigate.to(kind === "income" ? "/categories?kind=income" : "/categories");
  };

  const pickNewCategory = (created: ManagedCategory) => {
    dispatch({ type: "categoryCreated", category: created });
    void sync.cached("bootstrap", fetchBootstrap, (b) => dispatch({ type: "bootstrap", bootstrap: b })).catch(() => {});
  };

  const pickItem = (suggestion: ItemSuggestion) => dispatch({ type: "pickItem", suggestion });
  const changeItem = (item: string) => dispatch({ type: "item", item });

  const changeHidden = async (s: ItemSuggestion, hidden: boolean) => {
    if (categoryId === null) return;
    try {
      await setItemHidden(categoryId, s.item, hidden);
      await reloadSuggestions(categoryId);
    } catch (err) {
      setError((err as Error).message);
    }
  };

  const save = async () => {
    if (!draft || saving) return;
    const change = submissionOf(draft, { id: crypto.randomUUID(), source: deviceSource(), now: new Date().toISOString() });
    if (!change) return;
    setSaving(true);
    setError(null);
    try {
      await sync.enqueue(change);
      navigate.back("/");
    } catch (err) {
      setError((err as Error).message);
      setSaving(false);
    }
  };

  const remove = async () => {
    if (!editing) return;
    setSaving(true);
    setError(null);
    try {
      await sync.enqueue({ type: "delete", id: editing.id, version: editing.version, source: deviceSource(), preview: editing });
      navigate.back("/");
    } catch (err) {
      setError((err as Error).message);
      setConfirmingDelete(false);
      setSaving(false);
    }
  };

  const header = (
    <header className="page-header flex shrink-0 items-center">
      <Button variant="ghost" size="icon" className="-ml-2 size-11" aria-label="返回" onClick={() => navigate.back("/")}>
        <RiArrowLeftSLine className="size-6.5" />
      </Button>
      <Tabs value={kind} onValueChange={(v) => dispatch({ type: "kind", kind: v as Kind })} className="mx-auto">
        <TabsList variant="line" className="gap-4 p-0 group-data-horizontal/tabs:h-11">
          {KINDS.map(([k, label]) => (
            <TabsTrigger
              key={k}
              value={k}
              disabled={editing !== null && (k === "transfer") !== (editing.kind === "transfer")}
              className="h-full px-2.5 text-base font-normal text-muted-foreground after:bg-primary data-active:font-semibold data-active:text-primary"
            >
              {label}
            </TabsTrigger>
          ))}
        </TabsList>
      </Tabs>
      {editing ? (
        <Button
          variant="ghost"
          size="icon"
          className="-mr-2 size-11 text-muted-foreground"
          aria-label="刪除這筆交易"
          disabled={saving}
          onClick={() => setConfirmingDelete(true)}
        >
          <RiDeleteBinLine className="size-5.5" />
        </Button>
      ) : isTransfer ? (
        <span className="-mr-2 size-11 shrink-0" />
      ) : (
        <Button
          variant="ghost"
          className="-mr-2 h-11 w-11 rounded-[12px] px-0 text-sm font-normal text-muted-foreground"
          onClick={openCategories}
        >
          管理
        </Button>
      )}
    </header>
  );

  if (!draft || !view) {
    return (
      <main className="page flex h-dvh flex-col">
        {header}
        {error && <p className="pb-2 text-sm text-destructive">{error}</p>}
      </main>
    );
  }

  const { bootstrap, item, note, date } = draft;
  const { category, amounts } = view;
  const suggestions = suggested && suggested.categoryId === categoryId ? suggested.data : null;

  return (
    <main className="page flex h-dvh flex-col">
      {header}

      {error && <p className="pb-2 text-sm text-destructive">{error}</p>}

      {isTransfer ? (
        <TransferPicker
          accounts={bootstrap.paymentAccounts}
          transfer={draft.transfer}
          onChange={(transfer) => dispatch({ type: "transfer", transfer })}
        />
      ) : (
        <ToggleGroup
          className="grid w-auto flex-1 grid-cols-4 content-start items-stretch gap-1 overflow-y-auto pb-2"
          value={categoryId === null ? [] : [String(categoryId)]}
          onValueChange={(value) => value.length > 0 && dispatch({ type: "category", categoryId: Number(value[0]) })}
        >
          <AddCategoryCell onClick={() => setSheet("category")} />
          {view.categories.map((c) => <CategoryCell key={c.id} category={c} selected={c.id === categoryId} />)}
        </ToggleGroup>
      )}

      <section
        ref={panel.ref}
        style={panel.style}
        className="-mx-4 flex shrink-0 flex-col gap-2 rounded-t-[24px] bg-secondary px-4 pt-3 pb-[calc(12px+env(safe-area-inset-bottom))]"
      >
        <div className="flex h-[61px] shrink-0 items-center gap-2 border-b border-rule pb-3">
          {isTransfer ? (
            <TransferIcon className="bg-card" />
          ) : (
            category && !view.paidAtHome && <CategoryIcon icon={category.icon} color={null} />
          )}
          {!isTransfer && <CurrencyButton currency={view.currency} fixed={view.currencyFixed} onClick={() => setSheet("currency")} />}
          {amounts.type === "blocked" ? (
            <p role="alert" className="flex h-10 min-w-0 flex-1 items-center justify-end px-2 text-sm text-destructive">
              {amounts.message}
            </p>
          ) : amounts.type === "two" ? (
            amounts.boxes.map((box) => (
              <ExchangeBox
                key={box.side}
                label={box.label}
                currency={box.currency}
                value={box.value}
                expr={box.expr}
                problem={box.problem}
                empty={box.empty}
                active={box.active}
                small={amounts.small}
                onClick={() => dispatch({ type: "side", side: box.side })}
              />
            ))
          ) : (
            <AmountBox
              value={amounts.value}
              caption={amounts.caption}
              estimate={amounts.estimate}
              problem={amounts.problem}
              empty={amounts.empty}
              foreign={amounts.foreign}
            />
          )}
          {!isTransfer && (
            <PaperInput
              className={cn("shrink-0", view.paidAtHome ? "w-1/4" : "w-[30%]")}
              placeholder={category?.name ?? "品項"}
              aria-label="品項"
              value={item}
              onChange={(e) => changeItem(e.currentTarget.value)}
            />
          )}
        </div>

        <div className="flex h-8 items-center gap-1.5 overflow-x-auto [scrollbar-width:none]">
          {isTransfer ? (
            view.rateCaption !== null && <span className="px-1 text-sm text-muted-foreground tabular-nums">{view.rateCaption}</span>
          ) : category ? (
            <>
              <Chip on={!item.trim()} onClick={() => changeItem("")}>{category.name}</Chip>
              {suggestions?.quick.map((s) => (
                <Chip key={s.item} on={item === s.item} onClick={() => pickItem(s)}>{s.item}</Chip>
              ))}
              <Chip onClick={() => setSheet("items")}>更多…</Chip>
            </>
          ) : (
            <span className="px-1 text-sm text-muted-foreground">先選一個小類</span>
          )}
        </div>

        <div className="flex h-8 items-center gap-1.5 overflow-x-auto [scrollbar-width:none] [&_svg]:text-muted-foreground">
          {view.paymentLabel !== null && (
            <Chip onClick={() => setSheet("payment")}>
              {kind === "income" ? <RiWallet3Line className="size-4" /> : <RiBankCardLine className="size-4" />}
              {view.paymentLabel}
            </Chip>
          )}
          <Chip className={cn("max-w-[60%]", view.tagNames && "text-primary")} onClick={() => setSheet("tags")}>
            <RiPriceTag3Line className="size-4" />
            <span className="truncate">{view.tagNames || "標籤"}</span>
          </Chip>
          <Chip className={cn("max-w-[45%]", note.trim() && "text-primary")} onClick={() => setSheet("note")}>
            <RiStickyNoteLine className="size-4" />
            <span className="truncate">{note.trim() || "備註"}</span>
          </Chip>
        </div>

        <div
          ref={dateBar.ref}
          style={dateBar.style}
          className="flex h-11 items-center justify-between rounded-[14px] bg-card text-sm"
        >
          <Button
            variant="ghost"
            size="icon"
            className="h-full w-12 hover:bg-transparent"
            aria-label="前一天"
            onClick={() => dispatch({ type: "shiftDate", days: -1 })}
          >
            <RiArrowLeftSLine className="size-5 text-muted-foreground" />
          </Button>
          <Button variant="ghost" className="h-full flex-1 text-sm font-normal hover:bg-transparent" onClick={() => setSheet("date")}>
            {formatDay(date)}
          </Button>
          <Button
            variant="ghost"
            size="icon"
            className="h-full w-12 hover:bg-transparent"
            aria-label="後一天"
            onClick={() => dispatch({ type: "shiftDate", days: 1 })}
          >
            <RiArrowRightSLine className="size-5 text-muted-foreground" />
          </Button>
        </div>

        <div className="mt-2 grid auto-rows-[48px] grid-cols-5 gap-1.5">
          {KEYS.map((key) => (
            <Key
              key={key}
              variant="ghost"
              className={cn(
                "bg-card text-[22px] font-normal tabular-nums hover:bg-card active:bg-muted disabled:opacity-35",
                INK_KEYS.includes(key) && "text-primary",
              )}
              disabled={amounts.type === "blocked"}
              onClick={() => dispatch({ type: "key", key })}
              aria-label={key === "back" ? "退格" : key}
            >
              {key === "back" ? <RiDeleteBack2Line className="size-6" /> : key}
            </Key>
          ))}
          <Key
            className="col-start-5 row-span-2 row-start-3 text-[22px] font-semibold disabled:opacity-35"
            disabled={!view.canSave || saving}
            onClick={save}
          >
            OK
          </Key>
        </div>
      </section>

      {!isTransfer && (
        <PaymentSheet
          open={sheet === "payment"}
          onClose={closeSheet}
          kind={kind}
          accounts={bootstrap.paymentAccounts}
          payment={draft.payment}
          onAccount={(accountId) => dispatch({ type: "account", accountId })}
          onMethod={(method) => dispatch({ type: "method", method })}
        />
      )}

      <CurrencySheet
        open={sheet === "currency"}
        onClose={closeSheet}
        currency={view.currency}
        lock={view.lock}
        epay={view.epayFromHome}
        onPick={(currency) => {
          dispatch({ type: "currency", currency });
          closeSheet();
        }}
      />

      <ItemsSheet
        open={sheet === "items"}
        onClose={closeSheet}
        items={suggestions?.items ?? []}
        selected={item}
        onPick={(s) => {
          pickItem(s);
          closeSheet();
        }}
        onHiddenChange={changeHidden}
      />

      {!isTransfer && (
        <CategorySheet
          open={sheet === "category"}
          onClose={closeSheet}
          kind={kind}
          groups={groupsOf(bootstrap, kind)}
          category={null}
          defaultGroupId={
            groupsOf(bootstrap, kind).find((g) => g.categories.some((c) => c.id === categoryId))?.id ??
            groupsOf(bootstrap, kind)[0]?.id ??
            0
          }
          onSaved={pickNewCategory}
        />
      )}

      <TagSheet
        open={sheet === "tags"}
        onClose={closeSheet}
        tags={bootstrap.tags}
        selected={draft.tagIds}
        onSelectedChange={(tagIds) => dispatch({ type: "tags", tagIds })}
        onCreated={(tag) => dispatch({ type: "tagCreated", tag })}
      />

      <Sheet open={sheet === "note"} onClose={closeSheet} title="備註">
        <form onSubmit={(e) => { e.preventDefault(); closeSheet(); }}>
          <PaperInput
            autoFocus
            placeholder="可以不填，例如 日亞、和朋友"
            aria-label="備註"
            value={note}
            onChange={(e) => dispatch({ type: "note", note: e.currentTarget.value })}
          />
        </form>
      </Sheet>

      <Sheet open={sheet === "date"} onClose={closeSheet} title="交易日">
        <Calendar
          mode="single"
          locale={zhTW}
          required
          selected={parseDate(date)}
          defaultMonth={parseDate(date)}
          components={{ DayButton: DayCell }}
          onSelect={(d) => {
            dispatch({ type: "date", date: toDateString(d) });
            closeSheet();
          }}
          className="mx-auto bg-transparent p-0 text-sm [--cell-size:--spacing(11)]"
        />
      </Sheet>

      {editing && (
        <DeleteDialog
          open={confirmingDelete}
          onOpenChange={setConfirmingDelete}
          tx={editing}
          deleting={saving}
          onConfirm={remove}
        />
      )}
    </main>
  );
}
