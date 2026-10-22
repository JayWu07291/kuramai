import { RiAddLine } from "@remixicon/react";
import { useEffect, useState } from "react";
import type { Navigate } from "../App";
import { fetchTransactions, type Transaction } from "../api";
import { formatDate, formatMonth, monthOf, today } from "../dates";
import { CategoryIcon } from "../icons";
import { Button } from "@/components/ui/button";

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
    <main className="page pb-[calc(96px+env(safe-area-inset-bottom))]">
      <header className="flex h-14 items-center gap-2">
        <h1 className="flex-1 text-[1.15rem] font-bold">{formatMonth(month)}</h1>
      </header>

      {error && <p className="text-destructive">{error}</p>}
      {transactions?.length === 0 && (
        <p className="mt-12 text-center text-muted-foreground">這個月還沒有記帳</p>
      )}

      <ul>
        {transactions?.map((tx) => (
          <li key={tx.id} className="flex items-center gap-3 border-b py-2.5">
            <CategoryIcon icon={tx.category.icon} color={tx.category.color} />
            <div className="flex min-w-0 flex-1 flex-col">
              <span className="truncate">{tx.item || tx.category.name}</span>
              <span className="flex items-center gap-1.5 text-[0.8rem] text-muted-foreground">
                {formatDate(tx.date)} · {tx.category.name}
                {tx.status === "pending" && (
                  <span className="size-1.5 rounded-full bg-primary opacity-70" title="尚未對帳" />
                )}
              </span>
            </div>
            <span className="text-expense tabular-nums">−{tx.amount.toLocaleString()}</span>
          </li>
        ))}
      </ul>

      <Button
        className="fixed right-[max(20px,calc(50vw-260px))] bottom-[calc(24px+env(safe-area-inset-bottom))] size-15 rounded-full shadow-fab"
        aria-label="記一筆"
        onClick={() => navigate("/new")}
      >
        <RiAddLine className="size-7" />
      </Button>
    </main>
  );
}
