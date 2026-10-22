import { RiAddLine, RiBookOpenLine } from "@remixicon/react";
import { type ReactNode, useEffect, useState } from "react";
import type { Navigate } from "../App";
import { fetchTransactions, type Transaction } from "../api";
import { formatDate, formatMonth, monthOf, today } from "../dates";
import { CategoryIcon } from "../icons";
import { useSquircle } from "@/components/squircle";
import { Button } from "@/components/ui/button";

/** 首頁的白紙卡片：平滑圓角，不加框線和陰影。 */
function PaperCard({ className, children }: { className?: string; children: ReactNode }) {
  const sq = useSquircle<HTMLElement>(18);
  return (
    <section ref={sq.ref} style={sq.style} className={`rounded-[18px] bg-card px-4 ${className ?? ""}`}>
      {children}
    </section>
  );
}

/** 依交易日分組，保留 API 回傳的順序（新的在前）。 */
function groupByDate(transactions: Transaction[]) {
  const days = new Map<string, Transaction[]>();
  for (const tx of transactions) days.set(tx.date, [...(days.get(tx.date) ?? []), tx]);
  return [...days];
}

export function HomePage({ navigate }: { navigate: Navigate }) {
  const month = monthOf(today());
  const [transactions, setTransactions] = useState<Transaction[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    fetchTransactions(month)
      .then((body) => setTransactions(body.transactions))
      .catch((err: Error) => setError(err.message));
  }, [month]);

  return (
    <main className="page flex flex-col gap-4 pb-[calc(96px+env(safe-area-inset-bottom))]">
      <header className="flex h-14 items-end border-b-2 border-foreground pb-2">
        <h1 className="text-[22px] leading-7 font-semibold">{formatMonth(month)}</h1>
      </header>

      {error && <p className="text-sm text-destructive">{error}</p>}

      {transactions?.length === 0 && (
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

      {/* 每天一張卡片；每筆只有小類圖示、品項和金額。 */}
      {transactions && groupByDate(transactions).map(([date, txs]) => (
        <PaperCard key={date}>
          <header className="flex justify-between border-b border-rule pt-3 pb-2 text-sm font-semibold">
            <span>{formatDate(date)}</span>
            <span className="text-expense tabular-nums">−{txs.reduce((sum, tx) => sum + tx.amount, 0).toLocaleString()}</span>
          </header>
          <ul>
            {txs.map((tx) => (
              <li key={tx.id} className="flex items-center gap-3 border-b py-3 last:border-b-0">
                <CategoryIcon icon={tx.category.icon} color={tx.category.color} />
                <span className="flex min-w-0 flex-1 items-center gap-2">
                  <span className="truncate">{tx.item || tx.category.name}</span>
                  {tx.status === "pending" && (
                    <span className="size-1.5 flex-none rounded-full bg-primary" role="img" aria-label="未對帳" />
                  )}
                </span>
                <span className="text-expense tabular-nums">−{tx.amount.toLocaleString()}</span>
              </li>
            ))}
          </ul>
        </PaperCard>
      ))}

      <Button
        className="fixed right-[max(20px,calc(50vw-260px))] bottom-[calc(24px+env(safe-area-inset-bottom))] size-14 rounded-full shadow-fab"
        aria-label="記一筆"
        onClick={() => navigate("/new")}
      >
        <RiAddLine className="size-7" />
      </Button>
    </main>
  );
}
