import { RiArrowLeftSLine, RiDeleteBack2Line } from "@remixicon/react";
import { type ComponentProps, useEffect, useState } from "react";
import { cn } from "cn";
import type { Navigate } from "../App";
import { type Bootstrap, type Category, createExpense, fetchBootstrap } from "../api";
import { formatDate, today } from "../dates";
import { CategoryIcon } from "../icons";
import { SquircleRing, useSquircle } from "@/components/squircle";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";

const KEYS = ["1", "2", "3", "4", "5", "6", "7", "8", "9", "00", "0", "back"] as const;
const MAX_DIGITS = 9;

const source = () => (matchMedia("(pointer: coarse)").matches ? "mobile" : "web");

/** 數字鍵和 OK：白紙底、沒有框線、平滑圓角。 */
function Key({ className, ...props }: ComponentProps<typeof Button>) {
  const sq = useSquircle<HTMLButtonElement>(14);
  return <Button ref={sq.ref} style={sq.style} className={cn("h-full rounded-[14px]", className)} {...props} />;
}

/** 小類格的一格：選中時白紙底＋墨藍內框。 */
function CategoryCell({ category, selected }: { category: Category; selected: boolean }) {
  const sq = useSquircle<HTMLButtonElement>(18);
  return (
    <ToggleGroupItem
      ref={sq.ref}
      style={sq.style}
      value={String(category.id)}
      className="relative h-auto flex-col gap-1 rounded-[18px] px-0.5 py-2 text-sm font-normal whitespace-normal hover:bg-transparent aria-pressed:bg-card data-pressed:bg-card"
    >
      <CategoryIcon icon={category.icon} color={category.color} />
      <span>{category.name}</span>
      {selected && <SquircleRing shape={sq.shape} className="text-primary" />}
    </ToggleGroupItem>
  );
}

/** 品項輸入框：沒有外框；聚焦時畫內框（shadcn/ui 的外光暈會被 clip-path 裁掉）。 */
function ItemInput(props: ComponentProps<typeof Input>) {
  const sq = useSquircle<HTMLDivElement>(12);
  const [focused, setFocused] = useState(false);
  return (
    <div ref={sq.ref} style={sq.style} className="relative w-[36%] shrink-0 rounded-[12px]">
      <Input
        className="h-10 rounded-[12px] border-transparent bg-card px-3 text-base focus-visible:border-transparent focus-visible:ring-0 md:text-base dark:bg-card"
        onFocus={() => setFocused(true)}
        onBlur={() => setFocused(false)}
        {...props}
      />
      {focused && <SquircleRing shape={sq.shape} className="text-primary" />}
    </div>
  );
}

export function EntryPage({ navigate }: { navigate: Navigate }) {
  const [bootstrap, setBootstrap] = useState<Bootstrap | null>(null);
  const [categoryId, setCategoryId] = useState<number | null>(null);
  const [item, setItem] = useState("");
  const [digits, setDigits] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const date = today();
  const panel = useSquircle<HTMLElement>({
    topLeftCornerRadius: 24, topRightCornerRadius: 24, bottomLeftCornerRadius: 0, bottomRightCornerRadius: 0,
  });

  useEffect(() => {
    fetchBootstrap()
      .then(setBootstrap)
      .catch((err: Error) => setError(err.message));
  }, []);

  const categories = bootstrap?.expenseGroups.flatMap((g) => g.categories.filter((c) => !c.isSystem)) ?? [];
  const category = categories.find((c) => c.id === categoryId);
  const amount = Number(digits || "0");
  const canSave = category !== undefined && amount > 0 && !saving;

  const press = (key: (typeof KEYS)[number]) => {
    if (key === "back") return setDigits((d) => d.slice(0, -1));
    setDigits((d) => {
      const next = (d + key).replace(/^0+/, "");
      return next.length > MAX_DIGITS ? d : next;
    });
  };

  const save = async () => {
    if (!canSave || !category) return;
    setSaving(true);
    setError(null);
    try {
      await createExpense({
        id: crypto.randomUUID(),
        kind: "expense",
        date,
        // 品項沒填時用小類名（GLOSSARY「品項」）。
        item: item.trim() || category.name,
        note: null,
        categoryId: category.id,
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
      <header className="flex h-14 shrink-0 items-center gap-2">
        <Button variant="ghost" size="icon" className="-ml-2 size-11" aria-label="返回" onClick={() => navigate("/")}>
          <RiArrowLeftSLine className="size-6.5" />
        </Button>
        {/* 收入、轉帳分頁在 #4、#10 加上；先用分頁的選中樣式顯示「支出」。 */}
        <h1 className="flex-1 text-base font-semibold text-primary">
          <span className="border-b-2 border-primary pb-1.5">支出</span>
        </h1>
        <span className="text-sm text-muted-foreground">今天 {formatDate(date)}</span>
      </header>

      {error && <p className="pb-2 text-sm text-destructive">{error}</p>}

      {/* 單選；再按一次已選的小類不會取消選取。 */}
      <ToggleGroup
        className="grid w-auto flex-1 grid-cols-4 content-start items-stretch gap-1 overflow-y-auto pb-2"
        value={categoryId === null ? [] : [String(categoryId)]}
        onValueChange={(value) => value.length > 0 && setCategoryId(Number(value[0]))}
      >
        {categories.map((c) => <CategoryCell key={c.id} category={c} selected={c.id === categoryId} />)}
      </ToggleGroup>

      {/* 下方固定面板：每一列固定高度，任何操作都不改變面板高度（docs/design/entry-page.md）。 */}
      <section
        ref={panel.ref}
        style={panel.style}
        className="-mx-4 flex shrink-0 flex-col gap-2 rounded-t-[24px] bg-secondary px-4 pt-4 pb-[calc(12px+env(safe-area-inset-bottom))]"
      >
        <div className="flex items-center gap-2 border-b border-rule pb-4">
          {category && <CategoryIcon icon={category.icon} color={category.color} />}
          <output className="h-10 min-w-0 flex-1 truncate px-2 text-right text-[28px] leading-10 tabular-nums">
            {amount.toLocaleString()}
          </output>
          <ItemInput
            placeholder={category?.name ?? "品項"}
            value={item}
            onChange={(e) => setItem(e.currentTarget.value)}
          />
        </div>
        {/* 數字鍵佔左邊三欄，OK 佔最右一欄的四列。運算鍵、AC 在 #4 加上。 */}
        <div className="mt-2 grid auto-rows-[48px] grid-cols-4 gap-1.5">
          {KEYS.map((key) => (
            <Key
              key={key}
              variant="ghost"
              className="bg-card text-[22px] font-normal tabular-nums hover:bg-card active:bg-muted"
              onClick={() => press(key)}
              aria-label={key === "back" ? "退格" : key}
            >
              {key === "back" ? <RiDeleteBack2Line className="size-6 text-primary" /> : key}
            </Key>
          ))}
          <Key
            className="col-start-4 row-span-4 row-start-1 text-[22px] font-semibold disabled:opacity-35"
            disabled={!canSave}
            onClick={save}
          >
            OK
          </Key>
        </div>
      </section>
    </main>
  );
}
