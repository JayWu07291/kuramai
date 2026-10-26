import {
  RiAddLine, RiArrowLeftSLine, RiArrowRightSLine, RiBankCardLine, RiCheckLine, RiDeleteBack2Line, RiDeleteBinLine, RiPriceTag3Line,
  RiStickyNoteLine, RiWallet3Line,
} from "@remixicon/react";
import { zhTW } from "date-fns/locale";
import { type ComponentProps, type FormEvent, useEffect, useState } from "react";
import { cn } from "cn";
import type { Navigate } from "../App";
import {
  type Bootstrap, type Category, type CategoryKind, createTag, type Currency, deviceSource, fetchBootstrap, fetchFxCost, fetchFxRate,
  fetchSuggestions, type FxState, type ItemSuggestion, type Kind, type ManagedCategory, type NewTransaction, type PaymentAccount,
  setItemHidden, type Suggestions, type Tag, type Transaction,
} from "../api";
import {
  type CalcKey, dropTrailingOperator, type Entry, entryAmount, hasOperator, OPERATORS, pressEntry, settle,
} from "../calculator";
import {
  categoryChoices, choosePayment, defaultPayment, defaultTransfer, editEntry, entersHomeAmount, epaysFromHome, exchangeCurrencies,
  initialEntry, type Payment, paymentLabel, suggestedPayment, type Transfer, transferCurrency, transferProblem,
} from "../entry-params";
import { formatDate, formatDay, parseDate, shiftDay, toDateString, today } from "../dates";
import {
  type CurrencyLock, currencyLock, estimateCaption, exchangeRateCaption, formatAmount, fxCostCaption, fxCostValue,
} from "../fx";
import { CategoryIcon, TransferIcon } from "../icons";
import { loadTransaction, sync } from "../offline";
import { editedPreview, previewOf } from "../queued";
import { CURRENCIES, HOME_CURRENCY } from "../../../worker/src/currency";
import { allowedMethods, methodRule, PAYMENT_METHOD_LABELS, PAYMENT_METHODS } from "../../../worker/src/payment";
import { CategorySheet } from "@/components/category-sheet";
import { ChoiceToggle, PaperInput, Sheet, TOP_CORNERS } from "@/components/paper";
import { SquircleRing, useSquircle } from "@/components/squircle";
import {
  AlertDialog, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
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

/** 計算機的鍵和 OK：白紙底、沒有框線、平滑圓角。 */
function Key({ className, ...props }: ComponentProps<typeof Button>) {
  const sq = useSquircle<HTMLButtonElement>(14);
  return <Button ref={sq.ref} style={sq.style} className={cn("h-full rounded-[14px]", className)} {...props} />;
}

/** 面板裡的小卡：白紙底、沒有框線；選中時淺藍底＋墨藍內框，不用實心主色，避免和 OK 搶。 */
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

/** 日曆的一天：平滑圓角，選中時淺藍底＋墨藍內框（CSS 的圓角和外框會被 clip-path 裁掉）。 */
function DayCell({ children, ...props }: ComponentProps<typeof CalendarDayButton>) {
  const sq = useSquircle<HTMLButtonElement>(12);
  return (
    <CalendarDayButton {...props} ref={sq.ref} style={{ ...props.style, ...sq.style }}>
      {children}
      {props.modifiers.selected && <SquircleRing shape={sq.shape} width={1.5} className="text-primary" />}
    </CalendarDayButton>
  );
}

/**
 * 小類格的一格：選中時白紙底＋墨藍內框。
 * 記帳頁的小類圖示一律用預設的中性色，不用小類自己的顏色，畫面才不會太花；首頁和分類頁照常用小類的顏色。
 */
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

/**
 * 圖示格的第一格：直接新增小類，支出和收入都有。圖示是米色圓底，和小類分得出來。
 * 拿掉 Button 預設的透明框線，高度才和小類格一樣，那一列不會被撐高。
 */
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

/**
 * 金額框固定 40px 高。只有台幣金額時用 28px 大字；有算式、上次金額、外幣或不能送出時，金額縮成 22px，
 * 下面一行 12px 小字放算式（或「上次金額」）、台幣估算和原因（空間不夠先截短算式，估算和原因一定完整）。
 * 還沒輸入時的「0」和上次金額用淡色，和真的輸入的金額分得出來。
 */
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

/**
 * 兩個金額的框：兌換的付出和換到、電子支付付外幣的原幣和台幣，點哪一個就輸入哪一個，正在輸入的那個畫 2px `primary` 內框。
 * 一律是縮小的樣子（22px 金額，下面一行寫「付出 TWD」和算式或原因），兩個框一樣寬、一樣高。
 * small 時金額是 16px：電子支付付外幣的框比較窄，長金額（例如 12,345.5）才放得下；兩個框一起縮，基線才對齊。
 */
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
      className={cn("relative flex h-10 min-w-0 flex-1 flex-col items-end justify-center rounded-[12px] px-2 tabular-nums", active && "bg-card")}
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

/**
 * 第一列的幣別按鈕：白紙底、40px 高，寫幣別代碼。
 * 付款帳戶是外幣帳戶時幣別鎖定成帳戶的幣別，畫灰色虛線內框（fixed）。
 */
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

/**
 * 幣別清單：每一列是代碼和中文名稱，目前的幣別打勾。幣別不能自由選時（台幣現金帳戶只能記台幣，
 * 外幣帳戶固定是帳戶的幣別）其他幣別變灰，最下面固定的一行說明原因；可以選時說明台幣金額怎麼來的。
 */
function CurrencySheet({ open, onClose, currency, lock, epay, onPick }: {
  open: boolean;
  onClose: () => void;
  currency: Currency;
  lock: CurrencyLock | null;
  /** 從台幣銀行帳戶用電子支付：外幣照 App 顯示的實際台幣金額記，不是估算。 */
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

/** 標籤面板：「非必要」排在第一個；也可以直接新增標籤，新增後馬上貼上。 */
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

/** 付款面板：上面一排付款帳戶、下面一排付款方式；收入只選存入哪個帳戶。 */
function PaymentSheet({ open, onClose, kind, accounts, payment, onChange }: {
  open: boolean;
  onClose: () => void;
  kind: CategoryKind;
  accounts: PaymentAccount[];
  payment: Payment;
  onChange: (payment: Payment) => void;
}) {
  const account = accounts.find((a) => a.id === payment.accountId);
  const allowed = allowedMethods(account?.isCash ?? false);
  const label = kind === "income" ? "存入帳戶" : "付款帳戶";
  return (
    <Sheet open={open} onClose={onClose} title={kind === "income" ? label : "付款帳戶和方式"}>
      {/* 標題和它的選項一組（組內 8px），組和組之間 20px，標題才看得出屬於哪一排。 */}
      <div className="flex flex-col gap-5">
        <section className="flex flex-col gap-2">
          <h3 className="text-sm text-muted-foreground">{label}</h3>
          {/* 單選；再按一次已選的項目不會取消選取。 */}
          <ToggleGroup
            spacing={1.5}
            className="w-full flex-wrap"
            aria-label={label}
            value={[String(payment.accountId)]}
            onValueChange={(value) => value.length > 0 && onChange(choosePayment(accounts, payment, Number(value[0])))}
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
              onValueChange={(value) => value.length > 0 && onChange({ ...payment, method: value[0] as Payment["method"] })}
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

/**
 * 轉帳的上方：轉出、轉入兩排帳戶標籤（44px 高），兩邊選同一個帳戶或兩個都是外幣帳戶時，下面一行紅字說明。
 * 幣別不同時是兌換，第一列換成付出和換到兩個金額框。
 * 說明那一行固定高度，出現或消失都不會讓畫面跳動。
 */
function TransferPicker({ accounts, transfer, problem, onChange }: {
  accounts: PaymentAccount[];
  transfer: Transfer;
  problem: string | null;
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
          {/* 單選；再按一次已選的帳戶不會取消選取。 */}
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
      <p className="h-5 text-sm text-destructive" role="alert">{problem}</p>
    </div>
  );
}

/**
 * 「更多」品項清單：這個小類用過的所有品項，包括超過 90 天沒用和隱藏的。
 * 點品項就填入；隱藏的品項不出現在常用品項列，在這裡可以取消隱藏。
 */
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

/** 刪除前的確認：白紙卡片、平滑圓角；只有「刪除」用朱紅，而且一定有文字。 */
function DeleteDialog({ open, onOpenChange, tx, deleting, onConfirm }: {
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

/** 金額框的數字：還沒輸入時是「0」，算式中途算不出來時是「…」，負號用「−」。 */
const showAmount = (shown: number | null, expr: string) =>
  shown === null ? (expr ? "…" : "0") : `${shown < 0 ? "−" : ""}${formatAmount(Math.abs(shown))}`;

/** 記帳頁；帶 editId 時是編輯畫面：帶入交易原本的內容，OK 存成修改，標題列右邊可以刪除。 */
export function EntryPage({ navigate, editId }: { navigate: Navigate; editId?: string }) {
  const [bootstrap, setBootstrap] = useState<Bootstrap | null>(null);
  const [kind, setKind] = useState<Kind>("expense");
  const [categoryId, setCategoryId] = useState<number | null>(null);
  const [item, setItem] = useState("");
  const [note, setNote] = useState("");
  const [entry, setEntry] = useState<Entry>({ expr: "", last: null });
  /** 兌換換到的金額；付出的金額是 entry。side 是計算機正在輸入的那一邊。 */
  const [toEntry, setToEntry] = useState<Entry>({ expr: "", last: null });
  const [side, setSide] = useState<"from" | "to">("from");
  const [suggested, setSuggested] = useState<{ categoryId: number; data: Suggestions } | null>(null);
  const [date, setDate] = useState(today);
  const [tags, setTags] = useState<Tag[]>([]);
  const [tagIds, setTagIds] = useState<number[]>([]);
  const [payment, setPayment] = useState<Payment | null>(null);
  const [transfer, setTransfer] = useState<Transfer | null>(null);
  const [currency, setCurrency] = useState<Currency>(HOME_CURRENCY);
  /** 記帳頁即時顯示估算用的匯率；key 是「幣別 交易日」，抓不到時 rate 是 null。 */
  const [fxRate, setFxRate] = useState<{ key: string; rate: number | null } | null>(null);
  /** 外幣帳戶在交易日之前的換匯成本；key 是「帳戶 交易日」，讀不到時 cost 是 null。 */
  const [fxCost, setFxCost] = useState<{ key: string; cost: FxState | null } | null>(null);
  const [sheet, setSheet] = useState<OpenSheet>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  /** 編輯中的交易（伺服器上的版本）；新增時是 null。 */
  const [editing, setEditing] = useState<Transaction | null>(null);
  const [confirmingDelete, setConfirmingDelete] = useState(false);
  const panel = useSquircle<HTMLElement>(TOP_CORNERS);
  const dateBar = useSquircle<HTMLDivElement>(14);
  const closeSheet = () => setSheet(null);

  useEffect(() => {
    if (editId) {
      // 離線也能改：分類和付款帳戶用快取，交易讀不到時用首頁帶過來的那筆。
      const fallback = (history.state as { transaction?: Transaction } | null)?.transaction;
      const bootstrapped = new Promise<Bootstrap>((resolve, reject) => {
        sync
          .cached("bootstrap", fetchBootstrap, (b) => {
            setBootstrap(b);
            setTags(b.tags);
            resolve(b);
          })
          .catch(reject);
      });
      Promise.all([bootstrapped, loadTransaction(editId, fallback)])
        .then(([b, tx]) => {
          const init = editEntry(tx, b);
          setEditing(tx);
          setCategoryId(init.categoryId);
          setNote(init.note);
          setDate(init.date);
          setTagIds(init.tagIds);
          setKind(init.kind);
          setEntry({ expr: init.expr, last: null });
          setToEntry({ expr: init.toExpr, last: null });
          setItem(init.item);
          setPayment(init.payment);
          setTransfer(init.transfer);
          setCurrency(init.currency);
          // 先用交易存的匯率，離線時估算也看得到；連得上時換成 API 的。
          if (tx.kind !== "transfer" && tx.foreign) setFxRate({ key: `${tx.foreign.currency} ${tx.date}`, rate: tx.foreign.rate });
        })
        .catch((err: Error) => setError(err.message));
      return;
    }
    // 新增時先用快取的分類和付款帳戶，離線也能記帳；API 的新資料只更新選項，不蓋掉已經帶入的預設值。
    let initialized = false;
    sync
      .cached("bootstrap", fetchBootstrap, (b) => {
        setBootstrap(b);
        setTags(b.tags);
        if (initialized) return;
        initialized = true;
        // 預設值是全域上次使用的付款帳戶和付款方式，網址參數（Apple Pay 捷徑）再覆蓋。
        const init = initialEntry(location.search, b);
        setKind(init.kind);
        setEntry({ expr: init.expr, last: null });
        setItem(init.item);
        setPayment(init.payment);
        setTransfer(defaultTransfer(b));
      })
      .catch((err: Error) => setError(err.message));
  }, [editId]);

  // 常用品項：換小類時重新讀；讀不到時這一列只有小類名，不擋記帳。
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

  const categories =
    bootstrap && kind !== "transfer"
      ? categoryChoices(bootstrap, kind, editing && editing.kind !== "transfer" ? editing : undefined)
      : [];
  const category = categories.find((c) => c.id === categoryId);
  const suggestions = suggested && suggested.categoryId === categoryId ? suggested.data : null;
  const { expr } = entry;
  const isTransfer = kind === "transfer";
  // 外幣可以記在台幣銀行帳戶上（刷卡、轉帳和收入是估算，電子支付照實記），或記在外幣帳戶上（固定是帳戶的幣別）；不能自由選時用規則的幣別，
  // 換回可以選的帳戶時原本選的外幣還在。
  const paymentAccount = bootstrap?.paymentAccounts.find((a) => a.id === payment?.accountId);
  const lock = isTransfer ? null : currencyLock(kind, paymentAccount);
  // 兌換（兩個帳戶幣別不同）：付出的金額是 entry，換到的是 toEntry。
  const exchange = isTransfer && bootstrap && transfer ? exchangeCurrencies(bootstrap.paymentAccounts, transfer) : null;
  // 同幣別外幣帳戶之間的轉帳：一個金額框，金額是原幣，和外幣帳戶付款一樣依換匯成本換算台幣。
  const transferIn: Currency =
    isTransfer && !exchange && bootstrap && transfer ? transferCurrency(bootstrap.paymentAccounts, transfer) : HOME_CURRENCY;
  const moved = transferIn !== HOME_CURRENCY;
  const fxCostPriced = lock?.fixed === true || moved;
  const entryCurrency: Currency = isTransfer ? transferIn : (lock?.currency ?? currency);
  const foreign = entryCurrency !== HOME_CURRENCY;
  // 從台幣銀行帳戶用電子支付付外幣：原幣金額是 entry，App 顯示實際扣的台幣金額是 toEntry，照實記不估算。
  const accounts = bootstrap?.paymentAccounts ?? [];
  const epayFromHome = !!payment && epaysFromHome(accounts, kind, payment);
  const actualHome = !!payment && entersHomeAmount(accounts, kind, payment, entryCurrency);
  // 兌換和電子支付付外幣有第二個金額框（toEntry），計算機輸入正在選的那一邊。
  const twoAmounts = exchange !== null || actualHome;
  const fxKey = `${entryCurrency} ${date}`;
  const rate = foreign && fxRate?.key === fxKey ? fxRate.rate : undefined;
  const activeSide = twoAmounts ? side : "from";
  // 外幣金額可以有兩位小數。
  const decimalsOf = (c: Currency) => (c === HOME_CURRENCY ? 0 : 2);
  const decimals = exchange ? decimalsOf(exchange.from) : foreign ? 2 : 0;
  const toDecimals = exchange ? decimalsOf(exchange.to) : 0;
  // 點常用品項帶入的上次金額：還沒輸入時用淡色顯示，直接按 OK 就用它記帳。
  const showLast = expr === "" && entry.last !== null;
  const { amount, problem } = entryAmount(entry, decimals);
  const { amount: toAmount, problem: toProblem } = entryAmount(toEntry, toDecimals);
  // 算式還沒打完時（例如 87+），先顯示前面那段的結果。
  const shown = showLast ? entry.last : settle(dropTrailingOperator(expr), decimals).amount;
  const toShown = settle(dropTrailingOperator(toEntry.expr), toDecimals).amount;
  // 電子支付付外幣的兩個框比較窄：任一邊超過 7 個字元時兩邊一起縮小。
  const paidValues = [showAmount(shown, expr), showAmount(toShown, toEntry.expr)];
  const paidSmall = paidValues.some((v) => v.length > 7);
  // 外幣帳戶付款：交易日之前的原幣餘額夠時用換匯成本，不夠或還沒換匯時用市場匯率估算（和伺服器一樣）；
  // 收入和同幣別的轉帳是流入，有換匯成本就用。換匯成本是幣別的，同幣別的轉帳讀轉出帳戶的。
  const fxCostAccount = moved ? transfer?.fromAccountId : fxCostPriced ? paymentAccount?.id : undefined;
  const fxCostKey = `${fxCostAccount} ${date}`;
  const cost = fxCostPriced && fxCost?.key === fxCostKey ? fxCost.cost : undefined;
  const inflow = moved || kind === "income";
  const fxValue = fxCostPriced && amount !== null ? fxCostValue(amount, cost, rate, inflow) : null;

  // 外幣的匯率：換幣別或交易日時重新讀；讀不到（離線、服務掛了）時存檔後由伺服器補算。
  useEffect(() => {
    if (!foreign) return;
    let current = true;
    fetchFxRate(entryCurrency, date)
      .then(({ rate }) => current && setFxRate({ key: fxKey, rate }))
      // 讀不到時保留手上的匯率（編輯時是交易存的），沒有才算抓不到。
      .catch(() => current && setFxRate((r) => (r?.key === fxKey && r.rate !== null ? r : { key: fxKey, rate: null })));
    return () => {
      current = false;
    };
  }, [foreign, entryCurrency, date, fxKey]);

  // 外幣帳戶的換匯成本：換帳戶或交易日時重新讀；讀不到（離線）時存檔後由伺服器算。
  useEffect(() => {
    if (fxCostAccount === undefined) return;
    let current = true;
    fetchFxCost(fxCostAccount, date, editing?.id)
      .then(({ balance, rate }) => current && setFxCost({ key: fxCostKey, cost: { balance, rate } }))
      .catch(() => current && setFxCost({ key: fxCostKey, cost: null }));
    return () => {
      current = false;
    };
  }, [fxCostAccount, date, editing?.id, fxCostKey]);

  const transferIssue = bootstrap && transfer ? transferProblem(bootstrap.paymentAccounts, transfer) : null;
  const ready = isTransfer ? transfer !== null && transferIssue === null : category !== undefined && payment !== null;
  const amountsReady = amount !== null && problem === null && (!twoAmounts || (toAmount !== null && toProblem === null));
  const canSave = ready && amountsReady && !saving;
  const tagNames = tags.filter((t) => tagIds.includes(t.id)).map((t) => `#${t.name}`).join(" ");

  /**
   * 分類頁的入口：帶著目前的分頁（支出或收入）過去。先把分頁寫進記帳頁的網址（和捷徑的 kind 參數一樣），
   * 從分類頁返回時還在同一個分頁。
   */
  const openCategories = () => {
    const params = new URLSearchParams(location.search);
    params.set("kind", kind);
    history.replaceState(history.state, "", `${location.pathname}?${params}`);
    navigate(kind === "income" ? "/categories?kind=income" : "/categories");
  };

  /** 新增的小類：先放進它的大類，馬上出現在圖示格裡並選起來，再向 API 重新讀分類。 */
  const pickNewCategory = (created: ManagedCategory) => {
    const { groupId, archived: _archived, ...category } = created;
    const key = kind === "income" ? "incomeGroups" : "expenseGroups";
    setBootstrap((b) =>
      b && {
        ...b,
        [key]: b[key].map((g) =>
          g.id === groupId && !g.categories.some((c) => c.id === category.id)
            ? { ...g, categories: [...g.categories.filter((c) => !c.isSystem), category, ...g.categories.filter((c) => c.isSystem)] }
            : g,
        ),
      },
    );
    setCategoryId(created.id);
    setEntry((e) => ({ ...e, last: null }));
    void sync.cached("bootstrap", fetchBootstrap, setBootstrap).catch(() => {});
  };

  /** 自己打品項或換回小類名時，上次金額就不算數了。 */
  const changeItem = (value: string) => {
    setItem(value);
    setEntry((e) => ({ ...e, last: null }));
  };

  /** 點常用品項：填入品項、金額框顯示上次金額，付款帳戶和付款方式換成這個品項上次用的值。 */
  const pickItem = (s: ItemSuggestion) => {
    setItem(s.item);
    // 上次金額是台幣，記外幣時不帶入。
    setEntry((e) => ({ ...e, last: foreign ? null : s.lastAmount }));
    if (bootstrap && payment) setPayment(suggestedPayment(bootstrap.paymentAccounts, payment, s.payment));
  };

  const changeHidden = async (s: ItemSuggestion, hidden: boolean) => {
    if (categoryId === null) return;
    try {
      await setItemHidden(categoryId, s.item, hidden);
      await reloadSuggestions(categoryId);
    } catch (err) {
      setError((err as Error).message);
    }
  };

  const switchKind = (next: Kind) => {
    setKind(next);
    setCategoryId(null);
    changeItem("");
    // 收入和支出的預設帳戶不同（上一筆收入存入的帳戶、上一筆支出的付款帳戶）。轉帳的帳戶另外記，切回來還在。
    if (bootstrap && next !== "transfer") setPayment(defaultPayment(bootstrap, next));
    // 第二個金額框（兌換換到的、電子支付的台幣）屬於原本的分頁。
    setToEntry({ expr: "", last: null });
    setSide("from");
  };

  /** 送出的欄位：轉帳只有轉出、轉入帳戶（兌換另外有換到的金額），支出和收入有小類和付款帳戶。 */
  const fieldsToSave = (total: number) => {
    const common = { date, note: note.trim() || null, amount: total, tagIds, source: deviceSource() };
    if (kind === "transfer") {
      if (!transfer || (exchange && toAmount === null)) return null;
      // 轉帳畫面沒有品項框；編輯時保留原本的品項。
      return { kind, ...common, item: item.trim(), ...transfer, toAmount: exchange ? toAmount : null };
    }
    if (!category || !payment || (actualHome && toAmount === null)) return null;
    return {
      kind,
      ...common,
      // 品項沒填時用小類名（GLOSSARY「品項」）。
      item: item.trim() || category.name,
      categoryId: category.id,
      paymentAccountId: payment.accountId,
      // 收入沒有付款方式。
      paymentMethod: kind === "expense" ? payment.method : null,
      currency: entryCurrency,
      homeAmount: actualHome ? toAmount : null,
    };
  };

  const save = async () => {
    const fields = canSave && amount !== null ? fieldsToSave(amount) : null;
    if (!fields) return;
    setSaving(true);
    setError(null);
    // 新增和修改都先寫進 outbox 就回首頁，離線也一樣；同步模組在背景送出，新增沿用同一個 UUID。
    const body: NewTransaction = { id: editing?.id ?? crypto.randomUUID(), ...fields };
    // 外幣帳戶依換匯成本換算（原幣餘額不夠時是市場匯率的估算），刷卡付外幣是估算。
    const preview = previewOf(
      body,
      {
        category,
        accounts: bootstrap?.paymentAccounts ?? [],
        tags,
        rate: (fxValue ? fxValue.rate : rate) ?? null,
        isEstimate: fxValue ? fxValue.isEstimate : true,
      },
      new Date().toISOString(),
    );
    try {
      // 修改時整組欄位都送，沒改到的欄位伺服器不會寫進稽核紀錄；帶著現在看到的 version，別的裝置改過時會 409。
      if (editing)
        await sync.enqueue({
          type: "update",
          id: editing.id,
          patch: { ...fields, version: editing.version },
          preview: editedPreview(editing, preview),
        });
      else await sync.enqueue({ type: "create", id: body.id, body, preview });
      navigate("/");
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
      navigate("/");
    } catch (err) {
      setError((err as Error).message);
      setConfirmingDelete(false);
      setSaving(false);
    }
  };

  return (
    <main className="page flex h-dvh flex-col">
      <header className="flex h-14 shrink-0 items-center">
        <Button variant="ghost" size="icon" className="-ml-2 size-11" aria-label="返回" onClick={() => navigate("/")}>
          <RiArrowLeftSLine className="size-6.5" />
        </Button>
        <Tabs value={kind} onValueChange={(v) => switchKind(v as Kind)} className="mx-auto">
          {/* 分頁的點擊區 44px 高，外觀不變。 */}
          <TabsList variant="line" className="gap-4 p-0 group-data-horizontal/tabs:h-11">
            {KINDS.map(([k, label]) => (
              <TabsTrigger
                key={k}
                value={k}
                // 轉帳不能改成支出或收入，反過來也不行（伺服器也會拒絕）。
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
          <span className="size-11" />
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

      {error && <p className="pb-2 text-sm text-destructive">{error}</p>}

      {isTransfer ? (
        bootstrap && transfer && (
          <TransferPicker accounts={bootstrap.paymentAccounts} transfer={transfer} problem={transferIssue} onChange={setTransfer} />
        )
      ) : (
        // 單選；再按一次已選的小類不會取消選取。
        <ToggleGroup
          className="grid w-auto flex-1 grid-cols-4 content-start items-stretch gap-1 overflow-y-auto pb-2"
          value={categoryId === null ? [] : [String(categoryId)]}
          onValueChange={(value) => {
            if (value.length === 0) return;
            setCategoryId(Number(value[0]));
            // 上次金額屬於原本小類的品項，換小類就不算數。品項留著，網址參數（Apple Pay 捷徑）帶入的品項才不會被清掉。
            setEntry((e) => ({ ...e, last: null }));
          }}
        >
          {bootstrap && <AddCategoryCell onClick={() => setSheet("category")} />}
          {categories.map((c) => <CategoryCell key={c.id} category={c} selected={c.id === categoryId} />)}
        </ToggleGroup>
      )}

      {/* 下方固定面板：每一列固定高度，任何操作都不改變面板高度（設計系統的 EntryPanel）。 */}
      <section
        ref={panel.ref}
        style={panel.style}
        className="-mx-4 flex shrink-0 flex-col gap-2 rounded-t-[24px] bg-secondary px-4 pt-4 pb-[calc(12px+env(safe-area-inset-bottom))]"
      >
        <div className="flex items-center gap-2 border-b border-rule pb-4">
          {/* 電子支付付外幣有兩個金額框，第一列放不下小類圖示；選中的小類在圖示格和常用品項的第一張看得到。 */}
          {isTransfer ? (
            <TransferIcon className="bg-card" />
          ) : (
            category && !actualHome && <CategoryIcon icon={category.icon} color={null} />
          )}
          {!isTransfer && <CurrencyButton currency={entryCurrency} fixed={fxCostPriced} onClick={() => setSheet("currency")} />}
          {exchange ? (
            <>
              <ExchangeBox
                label="付出"
                currency={exchange.from}
                value={showAmount(shown, expr)}
                expr={expr}
                problem={problem}
                empty={expr === ""}
                active={activeSide === "from"}
                onClick={() => setSide("from")}
              />
              <ExchangeBox
                label="換到"
                currency={exchange.to}
                value={showAmount(toShown, toEntry.expr)}
                expr={toEntry.expr}
                problem={toProblem}
                empty={toEntry.expr === ""}
                active={activeSide === "to"}
                onClick={() => setSide("to")}
              />
            </>
          ) : actualHome ? (
            <>
              <ExchangeBox
                label="原幣"
                currency={entryCurrency}
                value={paidValues[0]}
                expr={expr}
                problem={problem}
                empty={expr === ""}
                active={activeSide === "from"}
                small={paidSmall}
                onClick={() => setSide("from")}
              />
              <ExchangeBox
                label="台幣"
                currency={HOME_CURRENCY}
                value={paidValues[1]}
                expr={toEntry.expr}
                problem={toProblem}
                empty={toEntry.expr === ""}
                active={activeSide === "to"}
                small={paidSmall}
                onClick={() => setSide("to")}
              />
            </>
          ) : (
            <AmountBox
              value={showAmount(shown, expr)}
              // 同幣別外幣帳戶之間的轉帳沒有幣別按鈕，小字先寫幣別。
              caption={showLast ? "上次金額" : [moved && entryCurrency, hasOperator(expr) && expr].filter(Boolean).join(" ")}
              estimate={fxValue ? fxCostCaption(amount, fxValue) : foreign ? estimateCaption(amount, rate) : ""}
              problem={problem}
              empty={expr === ""}
              foreign={foreign}
            />
          )}
          {!isTransfer && (
            <PaperInput
              className={cn("shrink-0", actualHome ? "w-1/4" : "w-[30%]")}
              placeholder={category?.name ?? "品項"}
              aria-label="品項"
              value={item}
              onChange={(e) => changeItem(e.currentTarget.value)}
            />
          )}
        </div>

        {/*
          常用品項：第一張永遠是小類名（品項的預設值），換小類時這一列也不會消失。
          接著最多 5 個常用品項，最後是「更多…」。還沒選小類時放一行提示，不留一條空白。
          轉帳時這一列留空，高度不變；兌換時改成顯示換算的匯率。
        */}
        <div className="flex h-8 items-center gap-1.5 overflow-x-auto [scrollbar-width:none]">
          {isTransfer ? (
            exchange && (
              <span className="px-1 text-sm text-muted-foreground tabular-nums">
                {exchangeRateCaption(exchange.from, exchange.to, amount, toAmount)}
              </span>
            )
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

        {/* 摘要列的圖示用次要色，不和文字搶。 */}
        <div className="flex h-8 items-center gap-1.5 overflow-x-auto [scrollbar-width:none] [&_svg]:text-muted-foreground">
          {bootstrap && payment && !isTransfer && (
            <Chip onClick={() => setSheet("payment")}>
              {kind === "income" ? <RiWallet3Line className="size-4" /> : <RiBankCardLine className="size-4" />}
              {paymentLabel(bootstrap.paymentAccounts, kind, payment)}
            </Chip>
          )}
          <Chip className={cn("max-w-[60%]", tagNames && "text-primary")} onClick={() => setSheet("tags")}>
            <RiPriceTag3Line className="size-4" />
            <span className="truncate">{tagNames || "標籤"}</span>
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
          <Button variant="ghost" size="icon" className="h-full w-12 hover:bg-transparent" aria-label="前一天" onClick={() => setDate((d) => shiftDay(d, -1))}>
            <RiArrowLeftSLine className="size-5 text-muted-foreground" />
          </Button>
          <Button variant="ghost" className="h-full flex-1 text-sm font-normal hover:bg-transparent" onClick={() => setSheet("date")}>
            {formatDay(date)}
          </Button>
          <Button variant="ghost" size="icon" className="h-full w-12 hover:bg-transparent" aria-label="後一天" onClick={() => setDate((d) => shiftDay(d, 1))}>
            <RiArrowRightSLine className="size-5 text-muted-foreground" />
          </Button>
        </div>

        {/* 7 8 9 ÷ AC / 4 5 6 × ⌫ / 1 2 3 + OK / 00 0 . − OK */}
        <div className="mt-2 grid auto-rows-[48px] grid-cols-5 gap-1.5">
          {KEYS.map((key) => (
            <Key
              key={key}
              variant="ghost"
              className={cn(
                "bg-card text-[22px] font-normal tabular-nums hover:bg-card active:bg-muted",
                INK_KEYS.includes(key) && "text-primary",
              )}
              onClick={() => (activeSide === "to" ? setToEntry : setEntry)((e) => pressEntry(e, key))}
              aria-label={key === "back" ? "退格" : key}
            >
              {key === "back" ? <RiDeleteBack2Line className="size-6" /> : key}
            </Key>
          ))}
          <Key
            className="col-start-5 row-span-2 row-start-3 text-[22px] font-semibold disabled:opacity-35"
            disabled={!canSave}
            onClick={save}
          >
            OK
          </Key>
        </div>
      </section>

      {bootstrap && payment && !isTransfer && (
        <PaymentSheet
          open={sheet === "payment"}
          onClose={closeSheet}
          kind={kind}
          accounts={bootstrap.paymentAccounts}
          payment={payment}
          onChange={setPayment}
        />
      )}

      <CurrencySheet
        open={sheet === "currency"}
        onClose={closeSheet}
        currency={entryCurrency}
        lock={lock}
        epay={epayFromHome}
        onPick={(c) => {
          setCurrency(c);
          // 上次金額是台幣，換成外幣就不算數。
          if (c !== HOME_CURRENCY) setEntry((e) => ({ ...e, last: null }));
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

      {bootstrap && !isTransfer && (
        <CategorySheet
          open={sheet === "category"}
          onClose={closeSheet}
          kind={kind}
          groups={groupsOf(bootstrap, kind)}
          category={null}
          // 預設放在目前選的小類那個大類底下。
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
        tags={tags}
        selected={tagIds}
        onSelectedChange={setTagIds}
        onCreated={(tag) => {
          setTags((ts) => (ts.some((t) => t.id === tag.id) ? ts : [...ts, tag]));
          setTagIds((ids) => (ids.includes(tag.id) ? ids : [...ids, tag.id]));
        }}
      />

      <Sheet open={sheet === "note"} onClose={closeSheet} title="備註">
        <form onSubmit={(e) => { e.preventDefault(); closeSheet(); }}>
          <PaperInput
            autoFocus
            placeholder="可以不填，例如 日亞、和朋友"
            aria-label="備註"
            value={note}
            onChange={(e) => setNote(e.currentTarget.value)}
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
            setDate(toDateString(d));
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
