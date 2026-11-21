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

function groupByDate(transactions: Transaction[]) {
  const days = new Map<string, Transaction[]>();
  for (const tx of transactions) days.set(tx.date, [...(days.get(tx.date) ?? []), tx]);
  return [...days];
}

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
    } catch {}
  }, [hidden]);
  return [hidden, () => setHidden((h) => !h)] as const;
}

const formatSigned = (n: number) => `${n < 0 ? "−" : n > 0 ? "+" : ""}${Math.abs(n).toLocaleString()}`;

const SignedAmount = ({ value }: { value: number }) => (
  <span className={`tabular-nums ${value > 0 ? "text-income" : value < 0 ? "text-expense" : ""}`}>{formatSigned(value)}</span>
);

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
  const [reloads, setReloads] = useState(0);
  const pending = usePendingChanges();

  useEffect(() => {
    const url = urlWithMonth(location, month);
    if (url !== location.pathname + location.search + location.hash) history.replaceState(history.state, "", url);
  }, [month]);

  useEffect(() => {
    let current = true;
    setError(null);
    const snapshot = sync.pending();
    const load = async (): Promise<MonthData> => {
      const [summary, body] = await Promise.all([fetchSummary(month), fetchTransactions(month)]);
      return { summary, transactions: body.transactions };
    };
    sync
      .cached(`month:${month}`, load, async (d, fromCache) => {
        const merged = withQueued(d, await snapshot);
        if (!current) return;
        setData((prev) => (fromCache && prev?.summary.month === month ? prev : merged));
      })
      .then(({ failed }) => {
        if (current && failed instanceof LoginRequired) setError(`${failed.message}；目前顯示的是上次載入的資料`);
      })
      .catch((err: Error) => current && setError(err.message));
    return () => {
      current = false;
    };
  }, [month, pending, reloads]);

  const open = (tx: Transaction) => {
    if (tx.kind === "cash_count") {
      if (!navigator.onLine) return toast("現金盤點要連線才能修改");
      return setCounting({ account: { ...tx.account, currency: tx.foreign?.currency ?? HOME_CURRENCY }, editing: tx });
    }
    if (pending.some((c) => c.type === "create" && c.id === tx.id)) return toast("這筆還在等待送出，送出後才能修改");
    navigate.to(`/transactions/${tx.id}`, { transaction: tx });
  };

  const shown = data?.summary.month === month ? data : null;
  const showPending = shown?.transactions.some((tx) => tx.status !== "pending") ?? false;

  return (
    <main className="page flex flex-col gap-4 pb-[calc(96px+env(safe-area-inset-bottom))]">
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

      {shown && groupByDate(shown.transactions).map(([date, txs]) => (
        <PaperCard key={date}>
          <header className="flex justify-between border-b border-rule pt-3 pb-2 text-sm font-semibold">
            <span>{formatDate(date)}</span>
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
                        <span className="size-1.5 flex-none rounded-full bg-muted-foreground" role="img" aria-label="未對帳" />
                      )}
                    </span>
                    {tx.kind === "transfer" ? (
                      <span className="tabular-nums">
                        {tx.foreign ? `${tx.foreign.currency} ${formatAmount(tx.foreign.amount)}` : tx.amount.toLocaleString()}
                      </span>
                    ) : (
                      <span className="flex shrink-0 items-center gap-2">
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
