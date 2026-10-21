import { ChevronLeft, Delete } from "lucide-preact";
import { useEffect, useState } from "preact/hooks";
import type { Navigate } from "../App";
import { type Bootstrap, createExpense, fetchBootstrap } from "../api";
import { formatDate, today } from "../dates";
import { CategoryIcon } from "../icons";

const KEYS = ["1", "2", "3", "4", "5", "6", "7", "8", "9", "00", "0", "back"] as const;
const MAX_DIGITS = 9;

const source = () => (matchMedia("(pointer: coarse)").matches ? "mobile" : "web");

export function EntryPage({ navigate }: { navigate: Navigate }) {
  const [bootstrap, setBootstrap] = useState<Bootstrap | null>(null);
  const [categoryId, setCategoryId] = useState<number | null>(null);
  const [item, setItem] = useState("");
  const [digits, setDigits] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const date = today();

  useEffect(() => {
    fetchBootstrap()
      .then(setBootstrap)
      .catch((err: Error) => setError(err.message));
  }, []);

  const categories = bootstrap?.expenseGroups.flatMap((g) => g.categories.filter((c) => !c.isSystem)) ?? [];
  const amount = Number(digits || "0");
  const canSave = categoryId !== null && amount > 0 && !saving;

  const press = (key: (typeof KEYS)[number]) => {
    if (key === "back") return setDigits((d) => d.slice(0, -1));
    setDigits((d) => {
      const next = (d + key).replace(/^0+/, "");
      return next.length > MAX_DIGITS ? d : next;
    });
  };

  const save = async () => {
    if (!canSave) return;
    setSaving(true);
    setError(null);
    try {
      await createExpense({
        id: crypto.randomUUID(),
        kind: "expense",
        date,
        item,
        note: null,
        categoryId,
        amount,
        source: source(),
      });
      navigate("/");
    } catch (err) {
      setError((err as Error).message);
      setSaving(false);
    }
  };

  return (
    <main class="page entry">
      <header class="topbar">
        <button class="icon-button" aria-label="返回" onClick={() => navigate("/")}>
          <ChevronLeft size={26} />
        </button>
        <h1>支出</h1>
        <span class="topbar-date">{formatDate(date)}</span>
      </header>

      <div class="category-grid">
        {categories.map((c) => (
          <button
            key={c.id}
            class={`category-cell${c.id === categoryId ? " selected" : ""}`}
            onClick={() => setCategoryId(c.id)}
          >
            <CategoryIcon icon={c.icon} color={c.color} />
            <span>{c.name}</span>
          </button>
        ))}
      </div>

      <section class="entry-panel">
        {error && <p class="error">{error}</p>}
        <div class="entry-fields">
          <input
            class="item-input"
            placeholder="品項"
            value={item}
            onInput={(e) => setItem(e.currentTarget.value)}
          />
          <output class="amount">{amount.toLocaleString()}</output>
        </div>
        <div class="keypad">
          {KEYS.map((key) => (
            <button key={key} onClick={() => press(key)} aria-label={key === "back" ? "退格" : key}>
              {key === "back" ? <Delete size={24} /> : key}
            </button>
          ))}
          <button class="ok" disabled={!canSave} onClick={save}>
            OK
          </button>
        </div>
      </section>
    </main>
  );
}
