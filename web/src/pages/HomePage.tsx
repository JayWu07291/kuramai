import {
  RiAddLine, RiArrowLeftSLine, RiArrowRightSLine, RiBankLine, RiBookOpenLine, RiEyeLine, RiEyeOffLine, RiSettings3Line,
  RiUploadCloud2Line,
} from "@remixicon/react";
import { Fragment, useEffect, useState } from "react";
import { toast } from "sonner";
import { LoginRequired } from "../access-login";
import type { Navigate } from "../App";
import { fetchSummary, fetchTransactions, type MonthlySummary, type Transaction } from "../api";
import { formatDate, formatMonth, monthOf, shiftMonth, today } from "../dates";
import { formatAmount } from "../fx";
import { monthFromUrl, urlWithMonth } from "../home-month";
import { CategoryIcon, TransferIcon } from "../icons";
import { sync, usePendingChanges } from "../offline";
import { type MonthData, withQueued } from "../queued";
import { dayTotal, hasFxGainLoss, signedAmount } from "../totals";
import { HOME_CURRENCY } from "../../../worker/src/currency";
import { BalanceDonut } from "@/components/balance-donut";
import { type CashCountTarget, CashCountSheet } from "@/components/cash-count-sheet";
import { PaperCard } from "@/components/paper";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";

const HIDE_BALANCE_KEY = "ledger.hideBalance";

/** 依交易日分組，保留 API 回傳的順序（新的在前）。 */
function groupByDate(transactions: Transaction[]) {
  const days = new Map<string, Transaction[]>();
  for (const tx of transactions) days.set(tx.date, [...(days.get(tx.date) ?? []), tx]);
  return [...days];
}

/** 結餘是否隱藏，存在這台裝置上，重新打開 App 後維持原狀。 */
function useBalanceHidden() {
  const [hidden, setHidden] = useState(() => {
    try {
      return localStorage.getItem(HIDE_BALANCE_KEY) === "1";
    } catch {
      return false;
    }
  });
  useEffect(() => {
    try {
      localStorage.setItem(HIDE_BALANCE_KEY, hidden ? "1" : "0");
    } catch {
      // 無痕視窗或封鎖網站資料時存不了，只影響下次打開的預設值。
    }
  }, [hidden]);
  return [hidden, () => setHidden((h) => !h)] as const;
}

/** 帶正負號的金額：「−1,234」「+1,234」，0 不加符號。 */
const formatSigned = (n: number) => `${n < 0 ? "−" : n > 0 ? "+" : ""}${Math.abs(n).toLocaleString()}`;

/** 交易列和當天合計的金額：收入用 income 加「+」，支出用 expense 加「−」。 */
const SignedAmount = ({ value }: { value: number }) => (
  <span className={`tabular-nums ${value > 0 ? "text-income" : value < 0 ? "text-expense" : ""}`}>{formatSigned(value)}</span>
);

/** 月支出、月收入和中間顯示結餘的甜甜圈圖；點圓圈中間可以隱藏結餘。 */
function SummaryCard({ summary }: { summary: MonthlySummary | null }) {
  const [hidden, toggleHidden] = useBalanceHidden();
  const balance = summary?.balance ?? 0;
  const balanceText = !summary ? "—" : hidden ? "••••" : formatSigned(balance);
  const EyeIcon = hidden ? RiEyeOffLine : RiEyeLine;

  return (
    <PaperCard className="flex items-center gap-5 py-4">
      <div className="relative size-36 flex-none">
        <BalanceDonut expense={summary?.expense ?? 0} income={summary?.income ?? 0} />
        <Button
          variant="ghost"
          className="absolute inset-3 h-auto flex-col gap-0.5 rounded-full font-normal hover:bg-transparent active:bg-muted active:not-aria-[haspopup]:translate-y-0"
          aria-label={hidden ? "顯示結餘" : "隱藏結餘"}
          aria-pressed={hidden}
          onClick={toggleHidden}
        >
          <span className="flex items-center gap-1 text-xs text-muted-foreground">
            結餘 <EyeIcon className="size-3.5" />
          </span>
          {/* 結餘是卡片的主數字，用 28px；太長會撐破圓心時退回 22px。 */}
          <span
            className={`tabular-nums ${balanceText.length > 7 ? "text-[22px] leading-7" : "text-[28px] leading-9"} ${
              hidden || balance === 0 ? "" : balance < 0 ? "text-expense" : "text-income"
            }`}
          >
            {balanceText}
          </span>
        </Button>
      </div>
      <dl className="flex min-w-0 flex-1 flex-col gap-3">
        <div>
          <dt className="text-sm text-muted-foreground">月支出</dt>
          <dd className="truncate text-[22px] leading-7 text-expense tabular-nums">
            {summary ? formatSigned(-summary.expense) : "—"}
          </dd>
        </div>
        <div>
          <dt className="text-sm text-muted-foreground">月收入</dt>
          <dd className="truncate text-[22px] leading-7 text-income tabular-nums">
            {summary ? formatSigned(summary.income) : "—"}
          </dd>
        </div>
      </dl>
    </PaperCard>
  );
}

export function HomePage({ navigate }: { navigate: Navigate }) {
  const [month, setMonth] = useState(() => monthFromUrl(location, monthOf(today())));
  const [data, setData] = useState<MonthData | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [counting, setCounting] = useState<CashCountTarget | null>(null);
  /** 修改或刪除現金盤點後加一，重新載入這個月。 */
  const [reloads, setReloads] = useState(0);
  const pending = usePendingChanges();

  // 月份寫進網址，返回首頁或重新登入回來時才回得到這個月。用 replaceState 不新增紀錄，iOS 邊緣滑動的層級才不會亂。
  useEffect(() => {
    const url = urlWithMonth(location, month);
    if (url !== location.pathname + location.search + location.hash) history.replaceState(history.state, "", url);
  }, [month]);

  // 先顯示上次載入過的快取（離線時也看得到），再向 API 更新。outbox 有增減（送出了一筆）也重新載入。
  useEffect(() => {
    // 快速連按切換月份時，只採用目前這個月份的回應。
    let current = true;
    setError(null);
    // 還在排隊的交易在向 API 讀取之前取：讀取途中才送出的那筆，伺服器回傳裡沒有時仍然算進來，不會閃掉。
    const snapshot = sync.pending();
    const load = async (): Promise<MonthData> => {
      const [summary, body] = await Promise.all([fetchSummary(month), fetchTransactions(month)]);
      return { summary, transactions: body.transactions };
    };
    sync
      .cached(`month:${month}`, load, async (d, fromCache) => {
        const merged = withQueued(d, await snapshot);
        if (!current) return;
        // 已經顯示這個月份時，不再用比較舊的快取蓋掉。
        setData((prev) => (fromCache && prev?.summary.month === month ? prev : merged));
      })
      .then(({ failed }) => {
        // 有快取時更新失敗不會丟出。登入過期要讓使用者知道看到的是舊資料；離線等其他錯誤照舊只顯示快取。
        if (current && failed instanceof LoginRequired) setError(`${failed.message}；目前顯示的是上次載入的資料`);
      })
      .catch((err: Error) => current && setError(err.message));
    return () => {
      current = false;
    };
  }, [month, pending, reloads]);

  const open = (tx: Transaction) => {
    // 現金盤點改的是實際金額，要即時算帳上餘額，所以在這裡打開盤點面板，而且要連線。
    if (tx.kind === "cash_count") {
      if (!navigator.onLine) return toast("現金盤點要連線才能修改");
      return setCounting({ account: { ...tx.account, currency: tx.foreign?.currency ?? HOME_CURRENCY }, editing: tx });
    }
    // 排隊中的新增伺服器上還沒有，進編輯頁會讀不到。帶著這一筆過去，離線時編輯頁用它。
    if (pending.some((c) => c.type === "create" && c.id === tx.id)) return toast("這筆還在等待送出，送出後才能修改");
    navigate.to(`/transactions/${tx.id}`, { transaction: tx });
  };

  // 還沒載入完的月份不顯示上個月份的資料。
  const shown = data?.summary.month === month ? data : null;
  // 這個月全部都未對帳時（對帳上線前一定是這樣），每一列都有圓點等於沒有標示，所以只在混有已對帳的交易時才顯示。
  const showPending = shown?.transactions.some((tx) => tx.status !== "pending") ?? false;

  return (
    <main className="page flex flex-col gap-4 pb-[calc(96px+env(safe-area-inset-bottom))]">
      {/* 月份和切換按鈕置中；左邊是帳戶頁，右邊是設定頁，兩邊一樣寬，月份才會在正中間。 */}
      <header className="page-header flex items-center gap-1 border-b-2 border-foreground">
        <Button variant="ghost" size="icon" className="-ml-2 size-11" aria-label="帳戶" onClick={() => navigate.to("/accounts")}>
          <RiBankLine className="size-6" />
        </Button>
        <div className="flex flex-1 items-center justify-center gap-1">
          <Button variant="ghost" size="icon" className="size-11" aria-label="上個月" onClick={() => setMonth(shiftMonth(month, -1))}>
            <RiArrowLeftSLine className="size-6.5" />
          </Button>
          <h1 className="w-36 text-center text-[22px] leading-7 font-semibold tabular-nums">{formatMonth(month)}</h1>
          <Button variant="ghost" size="icon" className="size-11" aria-label="下個月" onClick={() => setMonth(shiftMonth(month, 1))}>
            <RiArrowRightSLine className="size-6.5" />
          </Button>
        </div>
        <Button variant="ghost" size="icon" className="-mr-2 size-11" aria-label="設定" onClick={() => navigate.to("/settings")}>
          <RiSettings3Line className="size-6" />
        </Button>
      </header>

      {error && <p className="text-sm text-destructive">{error}</p>}

      {pending.length > 0 && (
        <Badge variant="secondary" className="h-7 gap-1.5 self-center px-3 font-normal text-muted-foreground" role="status">
          <RiUploadCloud2Line />
          {pending.length} 筆等待送出
        </Badge>
      )}

      <SummaryCard summary={shown?.summary ?? null} />

      {shown?.transactions.length === 0 && (
        <PaperCard className="flex flex-col items-center gap-4 py-10 text-center">
          <span className="grid size-14 place-items-center rounded-full bg-secondary text-muted-foreground">
            <RiBookOpenLine className="size-6.5" />
          </span>
          <div className="flex flex-col gap-1">
            <strong className="font-semibold">這個月還沒有記帳</strong>
            <span className="text-sm text-muted-foreground">按右下角的 ＋ 記下第一筆</span>
          </div>
        </PaperCard>
      )}

      {/* 每天一張卡片；每筆只有小類圖示、品項和金額。整列是點擊區，點了進編輯。 */}
      {shown && groupByDate(shown.transactions).map(([date, txs]) => (
        <PaperCard key={date}>
          <header className="flex justify-between border-b border-rule pt-3 pb-2 text-sm font-semibold">
            <span>{formatDate(date)}</span>
            {/* 只有轉帳的那天沒有收支，不顯示合計；有匯兌損益的兌換算收支。 */}
            {txs.some((tx) => tx.kind !== "transfer" || hasFxGainLoss(tx)) && <SignedAmount value={dayTotal(txs)} />}
          </header>
          <ul>
            {txs.map((tx) => (
              <Fragment key={tx.id}>
                <li className="border-b last:border-b-0">
                  <button
                    type="button"
                    className="-mx-4 flex w-[calc(100%+2rem)] items-center gap-3 px-4 py-3 text-left active:bg-muted"
                    onClick={() => open(tx)}
                  >
                    {tx.kind === "transfer" ? (
                      <TransferIcon />
                    ) : (
                      <CategoryIcon icon={tx.category.icon} color={tx.category.color} />
                    )}
                    <span className="flex min-w-0 flex-1 items-center gap-2">
                      {tx.kind === "transfer" ? (
                        <span className="truncate">
                          <span className="sr-only">轉帳：</span>
                          {tx.fromAccount.name} → {tx.toAccount.name}
                        </span>
                      ) : (
                        <span className="truncate">{tx.item || tx.category.name}</span>
                      )}
                      {showPending && tx.status === "pending" && (
                        // 用灰色：墨水色只留給畫面上唯一的主要動作（＋記一筆）。
                        <span className="size-1.5 flex-none rounded-full bg-muted-foreground" role="img" aria-label="未對帳" />
                      )}
                    </span>
                    {tx.kind === "transfer" ? (
                      // 轉帳不是收入也不是支出：不加正負號，不用朱紅或松綠。同幣別外幣帳戶之間的轉帳寫原幣。
                      <span className="tabular-nums">
                        {tx.foreign ? `${tx.foreign.currency} ${formatAmount(tx.foreign.amount)}` : tx.amount.toLocaleString()}
                      </span>
                    ) : (
                      <span className="flex shrink-0 items-center gap-2">
                        {/* 估算金額用 Badge 標示，不靠顏色區分；還沒抓到匯率時金額先寫「—」。 */}
                        {tx.isEstimate && (
                          <Badge variant="secondary" className="font-normal text-muted-foreground">估算</Badge>
                        )}
                        {tx.amount === null ? (
                          <span className="text-muted-foreground" aria-label="估算金額還沒算出來">—</span>
                        ) : (
                          <SignedAmount value={signedAmount(tx)} />
                        )}
                      </span>
                    )}
                  </button>
                </li>
                {tx.kind === "transfer" && tx.fxGainLoss && hasFxGainLoss(tx) && (
                  // 外幣換回台幣的匯兌損益計入月支出，照支出另外畫一列，月支出和列表才對得上；它不是獨立的交易，點了打開那筆兌換。
                  <li className="border-b last:border-b-0">
                    <button
                      type="button"
                      className="-mx-4 flex w-[calc(100%+2rem)] items-center gap-3 px-4 py-3 text-left active:bg-muted"
                      onClick={() => open(tx)}
                    >
                      <CategoryIcon icon={tx.fxGainLoss.category.icon} color={tx.fxGainLoss.category.color} />
                      <span className="min-w-0 flex-1 truncate">{tx.fxGainLoss.category.name}</span>
                      <SignedAmount value={signedAmount(tx)} />
                    </button>
                  </li>
                )}
              </Fragment>
            ))}
          </ul>
        </PaperCard>
      ))}

      <Button
        className="fixed right-[max(20px,calc(50vw-260px))] bottom-[calc(24px+env(safe-area-inset-bottom))] size-14 rounded-full shadow-fab"
        aria-label="記一筆"
        onClick={() => navigate.to("/new")}
      >
        <RiAddLine className="size-7" />
      </Button>

      <CashCountSheet target={counting} onClose={() => setCounting(null)} onSaved={() => setReloads((n) => n + 1)} />
    </main>
  );
}
