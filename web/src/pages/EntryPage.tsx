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
 * 兩個金額的框：兌換的付出和換到、電子支付付外幣的原幣和台幣，點哪一個就輸入哪一個。兩個框都是白紙底，
 * 沒在輸入的那個也看得出是輸入框；正在輸入的那個畫 2px `primary` 內框。
 * 一律是縮小的樣子（22px 金額，下面一行寫「付出 TWD」和算式或原因），兩個框一樣寬、一樣高。
 * 框是 48px 高（第一列的高度），金額和說明離內框有一點距離，不會貼著。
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

/**
 * 轉帳的上方：轉出、轉入兩排帳戶標籤（44px 高）。幣別不同時是兌換，第一列換成付出和換到兩個金額框。
 * 兩邊選同一個帳戶或兩個不同的外幣帳戶時，原因寫在下方面板的金額區，帳戶一多也不會被擋住。
 */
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

/** 開始填草稿（起點），或草稿的動作；起點之前的動作沒有草稿可以改，直接略過。 */
type PageAction = { type: "start"; draft: Draft } | DraftAction;
const pageReducer = (draft: Draft | null, action: PageAction): Draft | null =>
  action.type === "start" ? action.draft : draft && reduceDraft(draft, action);

/** 記帳頁；帶 editId 時是編輯畫面：帶入交易原本的內容，OK 存成修改，標題列右邊可以刪除。 */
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
      // 離線也能改：分類和付款帳戶用快取，交易讀不到時用首頁帶過來的那筆。
      const fallback = (history.state as { transaction?: Transaction } | null)?.transaction;
      // API 的新資料可能比交易先到，草稿從最新的那份開始。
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
          // 現金盤點改的是實際金額，在首頁點開盤點面板改，不用記帳頁。
          if (tx.kind === "cash_count") throw new Error("現金盤點請從首頁點開修改");
          dispatch({ type: "start", draft: startEditing(tx, latest ?? b) });
        })
        .catch((err: Error) => setError(err.message));
      return;
    }
    // 新增時先用快取的分類和付款帳戶，離線也能記帳；API 的新資料只更新選項，不蓋掉已經帶入的預設值。
    let initialized = false;
    sync
      .cached("bootstrap", fetchBootstrap, (b) => {
        if (initialized) return dispatch({ type: "bootstrap", bootstrap: b });
        initialized = true;
        // 預設值是全域上次使用的付款帳戶和付款方式，網址參數（Apple Pay 捷徑）再覆蓋。
        dispatch({ type: "start", draft: startNew(b, location.search, today()) });
      })
      .catch((err: Error) => setError(err.message));
  }, [editId]);

  const categoryId = draft?.categoryId ?? null;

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

  const view = draft && viewOf(draft);

  // 外幣的匯率：草稿換幣別或交易日時重新讀；讀不到（離線、服務掛了）時存檔後由伺服器補算。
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

  // 外幣帳戶的換匯成本：草稿換帳戶或交易日時重新讀；讀不到（離線）時存檔後由伺服器算。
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

  /**
   * 分類頁的入口：帶著目前的分頁（支出或收入）過去。先把分頁寫進記帳頁的網址（和捷徑的 kind 參數一樣），
   * 從分類頁返回時還在同一個分頁。
   */
  const openCategories = () => {
    const params = new URLSearchParams(location.search);
    params.set("kind", kind);
    history.replaceState(history.state, "", `${location.pathname}?${params}`);
    navigate.to(kind === "income" ? "/categories?kind=income" : "/categories");
  };

  /** 新增的小類：馬上出現在圖示格裡並選起來，再向 API 重新讀分類。 */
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
    // 新增和修改都先寫進 outbox 就回首頁，離線也一樣；同步模組在背景送出，新增沿用同一個 UUID。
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
        // 和「管理」一樣寬，切換分頁時分頁列不會左右移動。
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

  // 分類和付款帳戶（還有編輯中的交易）讀到之前還沒有草稿：只有標題列和錯誤訊息。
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
        // 單選；再按一次已選的小類不會取消選取。
        <ToggleGroup
          className="grid w-auto flex-1 grid-cols-4 content-start items-stretch gap-1 overflow-y-auto pb-2"
          value={categoryId === null ? [] : [String(categoryId)]}
          onValueChange={(value) => value.length > 0 && dispatch({ type: "category", categoryId: Number(value[0]) })}
        >
          <AddCategoryCell onClick={() => setSheet("category")} />
          {view.categories.map((c) => <CategoryCell key={c.id} category={c} selected={c.id === categoryId} />)}
        </ToggleGroup>
      )}

      {/* 下方固定面板：每一列固定高度，任何操作都不改變面板高度（設計系統的 EntryPanel）。 */}
      <section
        ref={panel.ref}
        style={panel.style}
        className="-mx-4 flex shrink-0 flex-col gap-2 rounded-t-[24px] bg-secondary px-4 pt-3 pb-[calc(12px+env(safe-area-inset-bottom))]"
      >
        {/* 第一列固定 48px（兌換的金額框那麼高），上下各 12px；40px 的圖示和輸入框置中，看起來上下還是各 16px。 */}
        <div className="flex h-[61px] shrink-0 items-center gap-2 border-b border-rule pb-3">
          {/* 電子支付付外幣有兩個金額框，第一列放不下小類圖示；選中的小類在圖示格和常用品項的第一張看得到。 */}
          {isTransfer ? (
            <TransferIcon className="bg-card" />
          ) : (
            category && !view.paidAtHome && <CategoryIcon icon={category.icon} color={null} />
          )}
          {!isTransfer && <CurrencyButton currency={view.currency} fixed={view.currencyFixed} onClick={() => setSheet("currency")} />}
          {amounts.type === "blocked" ? (
            // 帳戶的組合不能轉帳：金額區不顯示金額，直接寫原因，不用捲動到帳戶標籤下面才看得到。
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

        {/*
          常用品項：第一張永遠是小類名（品項的預設值），換小類時這一列也不會消失。
          接著最多 5 個常用品項，最後是「更多…」。還沒選小類時放一行提示，不留一條空白。
          轉帳時這一列留空，高度不變；兌換時改成顯示換算的匯率（編輯外幣換回台幣時接著寫存下來的匯兌損益）。
        */}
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

        {/* 摘要列的圖示用次要色，不和文字搶。 */}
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

        {/* 7 8 9 ÷ AC / 4 5 6 × ⌫ / 1 2 3 + OK / 00 0 . − OK */}
        <div className="mt-2 grid auto-rows-[48px] grid-cols-5 gap-1.5">
          {KEYS.map((key) => (
            <Key
              key={key}
              variant="ghost"
              className={cn(
                "bg-card text-[22px] font-normal tabular-nums hover:bg-card active:bg-muted disabled:opacity-35",
                INK_KEYS.includes(key) && "text-primary",
              )}
              // 轉帳的組合不能轉時，計算機也不能輸入。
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
