import { RiAddLine, RiArrowLeftSLine, RiArrowRightSLine } from "@remixicon/react";
import { useCallback, useEffect, useState } from "react";
import type { Navigate } from "../App";
import { type CategoryKind, fetchCategories, type ManagedCategory, type ManagedGroup } from "../api";
import { CategoryIcon } from "../icons";
import { sync } from "../offline";
import { CategorySheet } from "@/components/category-sheet";
import { PaperCard } from "@/components/paper";
import { Button } from "@/components/ui/button";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";

const KINDS: [CategoryKind, string][] = [["expense", "支出"], ["income", "收入"]];

/** 網址的 ?kind=income 打開收入分頁，其他都是支出。記帳頁的「管理」帶著目前的分頁過來。 */
const kindOf = (search: string): CategoryKind => (new URLSearchParams(search).get("kind") === "income" ? "income" : "expense");

/** 大類裡的小類：依最近 90 天的筆數由多到少，和記帳頁一樣；系統小類一直排在最後。 */
const byUsage = (categories: ManagedCategory[]) =>
  [...categories].sort((a, b) => Number(a.isSystem) - Number(b.isSystem) || b.uses - a.uses);

/** 小類列：圖示、名稱，系統小類和封存的小類多一行說明。整列是點擊區，點了打開小類設定。 */
function CategoryRow({ category, note, onOpen }: { category: ManagedCategory; note?: string; onOpen: () => void }) {
  return (
    <li className="border-b last:border-b-0">
      <button
        type="button"
        className="-mx-4 flex h-16 w-[calc(100%+2rem)] items-center gap-3 px-4 text-left active:bg-muted"
        onClick={onOpen}
      >
        <CategoryIcon icon={category.icon} color={category.color} />
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="truncate">{category.name}</span>
          {note && <span className="truncate text-xs text-muted-foreground">{note}</span>}
        </span>
        <RiArrowRightSLine className="size-5 flex-none text-muted-foreground" />
      </button>
    </li>
  );
}

/** 每個大類卡片的最後一列：在這個大類底下新增小類。 */
function AddRow({ onAdd }: { onAdd: () => void }) {
  return (
    <li>
      <button
        type="button"
        className="-mx-4 flex h-16 w-[calc(100%+2rem)] items-center gap-3 px-4 text-left text-muted-foreground active:bg-muted"
        onClick={onAdd}
      >
        <span className="grid size-10 flex-none place-items-center rounded-full bg-secondary">
          <RiAddLine size={22} />
        </span>
        新增小類
      </button>
    </li>
  );
}

type Editing = { category: ManagedCategory | null; groupId: number };

type Groups = Record<CategoryKind, ManagedGroup[]>;

/** 分類頁：支出、收入兩個分頁，每個大類一張卡片，可以新增、設定和封存小類（設計系統的 CategoryRow）。 */
export function CategoriesPage({ navigate }: { navigate: Navigate }) {
  const [kind, setKind] = useState<CategoryKind>(() => kindOf(location.search));
  const [all, setAll] = useState<Groups | null>(null);
  const [error, setError] = useState<string | null>(null);
  // 關掉面板時保留內容，滑出的動畫中標題才不會變成「新增小類」。
  const [editing, setEditing] = useState<Editing>({ category: null, groupId: 0 });
  const [open, setOpen] = useState(false);
  const edit = (next: Editing) => {
    setEditing(next);
    setOpen(true);
  };

  const show = (body: { expenseGroups: ManagedGroup[]; incomeGroups: ManagedGroup[] }) =>
    setAll({ expense: body.expenseGroups, income: body.incomeGroups });

  // 先顯示上次載入過的快取（離線時也看得到），再向 API 更新。
  const load = useCallback(() => {
    setError(null);
    return sync.cached("categories", fetchCategories, show).catch((err: Error) => setError(err.message));
  }, []);
  useEffect(() => void load(), [load]);

  /** 改過之後直接向 API 讀，不先顯示快取裡改之前的樣子。 */
  const reload = () => fetchCategories().then(show).catch((err: Error) => setError(err.message));

  /** 換分頁時一起改網址，重新整理後還在同一個分頁。 */
  const switchKind = (next: CategoryKind) => {
    setKind(next);
    history.replaceState(history.state, "", next === "income" ? "/categories?kind=income" : "/categories");
  };

  // 從記帳頁進來時回到記帳頁；直接打開這一頁時回首頁。
  const back = () => (history.length > 1 ? history.back() : navigate("/"));

  const groups = all?.[kind] ?? [];
  const archived = groups.flatMap((g) => g.categories.filter((c) => c.archived).map((c) => ({ c, group: g.name })));

  return (
    <main className="page flex flex-col gap-4 pb-[calc(24px+env(safe-area-inset-bottom))]">
      <header className="flex h-14 items-center gap-1 border-b-2 border-foreground">
        <Button variant="ghost" size="icon" className="-ml-2 size-11" aria-label="返回" onClick={back}>
          <RiArrowLeftSLine className="size-6.5" />
        </Button>
        <h1 className="flex-1 text-center text-[22px] leading-7 font-semibold">分類</h1>
        {/* 和左邊的返回一樣寬，標題才會在正中間。 */}
        <span className="-mr-2 size-11" aria-hidden />
      </header>

      <Tabs value={kind} onValueChange={(v) => switchKind(v as CategoryKind)} className="self-center">
        {/* 分頁的點擊區 44px 高，和記帳頁的分頁一樣。 */}
        <TabsList variant="line" className="gap-4 p-0 group-data-horizontal/tabs:h-11">
          {KINDS.map(([k, label]) => (
            <TabsTrigger
              key={k}
              value={k}
              className="h-full px-2.5 text-base font-normal text-muted-foreground after:bg-primary data-active:font-semibold data-active:text-primary"
            >
              {label}
            </TabsTrigger>
          ))}
        </TabsList>
      </Tabs>

      {error && <p className="text-sm text-destructive">{error}</p>}

      {groups.map((g) => (
        <section key={g.id} className="flex flex-col gap-2">
          <h2 className="px-1 text-sm text-muted-foreground">{g.name}</h2>
          <PaperCard>
            <ul>
              {byUsage(g.categories.filter((c) => !c.archived)).map((c) => (
                <CategoryRow
                  key={c.id}
                  category={c}
                  note={c.isSystem ? "系統小類・現金盤點的差額記在這裡" : undefined}
                  onOpen={() => edit({ category: c, groupId: g.id })}
                />
              ))}
              <AddRow onAdd={() => edit({ category: null, groupId: g.id })} />
            </ul>
          </PaperCard>
        </section>
      ))}

      {archived.length > 0 && (
        <section className="flex flex-col gap-2">
          <h2 className="px-1 text-sm text-muted-foreground">已封存</h2>
          <PaperCard>
            <ul>
              {archived.map(({ c, group }) => (
                <CategoryRow key={c.id} category={c} note={group} onOpen={() => edit({ category: c, groupId: c.groupId })} />
              ))}
            </ul>
          </PaperCard>
        </section>
      )}

      <CategorySheet
        open={open}
        onClose={() => setOpen(false)}
        kind={kind}
        groups={groups}
        category={editing.category}
        defaultGroupId={editing.groupId}
        onSaved={() => void reload()}
      />
    </main>
  );
}
