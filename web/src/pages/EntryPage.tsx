import { RiArrowLeftSLine, RiDeleteBack2Line } from "@remixicon/react";
import { useEffect, useState } from "react";
import type { Navigate } from "../App";
import { type Bootstrap, createExpense, fetchBootstrap } from "../api";
import { formatDate, today } from "../dates";
import { CategoryIcon } from "../icons";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";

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
    <main className="page flex h-dvh flex-col">
      <header className="flex h-14 items-center gap-2">
        <Button
          variant="ghost"
          size="icon"
          className="-ml-2 size-10"
          aria-label="返回"
          onClick={() => navigate("/")}
        >
          <RiArrowLeftSLine className="size-6.5" />
        </Button>
        <h1 className="flex-1 text-[1.15rem] font-bold">支出</h1>
        <span className="text-muted-foreground">{formatDate(date)}</span>
      </header>

      {/* 單選；再按一次已選的小類不會取消選取。 */}
      <ToggleGroup
        className="grid w-auto flex-1 grid-cols-[repeat(auto-fill,minmax(72px,1fr))] content-start items-stretch gap-2 overflow-y-auto pb-3"
        value={categoryId === null ? [] : [String(categoryId)]}
        onValueChange={(value) => value.length > 0 && setCategoryId(Number(value[0]))}
      >
        {categories.map((c) => (
          <ToggleGroupItem
            key={c.id}
            value={String(c.id)}
            className="h-auto flex-col gap-1 rounded-xl px-0.5 py-2 text-[0.8rem] font-normal whitespace-normal data-pressed:bg-secondary data-pressed:outline-2 data-pressed:outline-solid data-pressed:outline-primary"
          >
            <CategoryIcon icon={c.icon} color={c.color} />
            <span>{c.name}</span>
          </ToggleGroupItem>
        ))}
      </ToggleGroup>

      <section className="-mx-4 rounded-t-2xl bg-card px-4 pt-3 pb-[calc(12px+env(safe-area-inset-bottom))]">
        {error && <p className="text-destructive">{error}</p>}
        <div className="mb-3 flex items-center gap-3">
          <Input
            className="h-auto flex-1 rounded-[10px] bg-background px-3 py-2.5 md:text-base dark:bg-background"
            placeholder="品項"
            value={item}
            onChange={(e) => setItem(e.currentTarget.value)}
          />
          <output className="text-[2rem] tabular-nums">{amount.toLocaleString()}</output>
        </div>
        {/* 數字鍵佔左邊三欄，OK 佔最右一欄的四列。 */}
        <div className="grid auto-rows-[56px] grid-cols-4 gap-2">
          {KEYS.map((key) => (
            <Button
              key={key}
              variant="secondary"
              className="h-full rounded-xl text-[1.4rem] font-normal"
              onClick={() => press(key)}
              aria-label={key === "back" ? "退格" : key}
            >
              {key === "back" ? <RiDeleteBack2Line className="size-6" /> : key}
            </Button>
          ))}
          <Button
            className="col-start-4 row-span-4 row-start-1 h-full rounded-xl text-[1.4rem] font-bold disabled:opacity-40"
            disabled={!canSave}
            onClick={save}
          >
            OK
          </Button>
        </div>
      </section>
    </main>
  );
}
