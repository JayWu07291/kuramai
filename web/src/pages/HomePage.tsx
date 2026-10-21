import { Plus } from "lucide-preact";
import { useEffect, useState } from "preact/hooks";
import type { Navigate } from "../App";
import { fetchTransactions, type Transaction } from "../api";
import { formatDate, formatMonth, monthOf, today } from "../dates";
import { CategoryIcon } from "../icons";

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
    <main class="page">
      <header class="topbar">
        <h1>{formatMonth(month)}</h1>
      </header>

      {error && <p class="error">{error}</p>}
      {transactions?.length === 0 && <p class="empty">這個月還沒有記帳</p>}

      <ul class="tx-list">
        {transactions?.map((tx) => (
          <li key={tx.id} class="tx-row">
            <CategoryIcon icon={tx.category.icon} color={tx.category.color} />
            <div class="tx-main">
              <span class="tx-item">{tx.item || tx.category.name}</span>
              <span class="tx-sub">
                {formatDate(tx.date)} · {tx.category.name}
                {tx.status === "pending" && <span class="pending-dot" title="尚未對帳" />}
              </span>
            </div>
            <span class="tx-amount">−{tx.amount.toLocaleString()}</span>
          </li>
        ))}
      </ul>

      <button class="fab" aria-label="記一筆" onClick={() => navigate("/new")}>
        <Plus size={28} />
      </button>
    </main>
  );
}
