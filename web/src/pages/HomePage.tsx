import { Plus } from "lucide-react";
import { useEffect, useState } from "react";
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
    <main className="page">
      <header className="topbar">
        <h1>{formatMonth(month)}</h1>
      </header>

      {error && <p className="error">{error}</p>}
      {transactions?.length === 0 && <p className="empty">這個月還沒有記帳</p>}

      <ul className="tx-list">
        {transactions?.map((tx) => (
          <li key={tx.id} className="tx-row">
            <CategoryIcon icon={tx.category.icon} color={tx.category.color} />
            <div className="tx-main">
              <span className="tx-item">{tx.item || tx.category.name}</span>
              <span className="tx-sub">
                {formatDate(tx.date)} · {tx.category.name}
                {tx.status === "pending" && <span className="pending-dot" title="尚未對帳" />}
              </span>
            </div>
            <span className="tx-amount">−{tx.amount.toLocaleString()}</span>
          </li>
        ))}
      </ul>

      <button className="fab" aria-label="記一筆" onClick={() => navigate("/new")}>
        <Plus size={28} />
      </button>
    </main>
  );
}
