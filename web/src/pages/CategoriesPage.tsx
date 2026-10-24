import { RiAddLine, RiArrowDownSLine, RiArrowLeftSLine, RiArrowRightSLine, RiArrowUpSLine } from "@remixicon/react";
import { useCallback, useEffect, useState } from "react";
import { toast } from "sonner";
import type { Navigate } from "../App";
import { fetchCategories, type ManagedCategory, type ManagedGroup, updateCategory } from "../api";
import { CategoryIcon } from "../icons";
import { sync } from "../offline";
import { CategorySheet } from "@/components/category-sheet";
import { PaperCard } from "@/components/paper";
import { Button } from "@/components/ui/button";

/**
 * 小類列：圖示、名稱，系統小類和封存的小類多一行說明。平常整列是點擊區，點了打開小類設定；
 * 排序時右邊換成上移、下移，整列不能點。
 */
function CategoryRow({ category, note, onOpen, sort }: {
  category: ManagedCategory;
  note?: string;
  onOpen: () => void;
  sort?: { onMove: (delta: -1 | 1) => void; first: boolean; last: boolean; busy: boolean };
}) {
  const body = (
    <>
      <CategoryIcon icon={category.icon} color={category.color} />
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="truncate">{category.name}</span>
        {note && <span className="truncate text-xs text-muted-foreground">{note}</span>}
      </span>
    </>
  );
  if (sort) {
    return (
      <li className="flex h-16 items-center gap-3 border-b last:border-b-0">
        {body}
        <Button
          variant="ghost"
          size="icon"
          className="size-11 text-muted-foreground disabled:opacity-35"
          aria-label={`${category.name}往前移`}
          disabled={sort.first || sort.busy}
          onClick={() => sort.onMove(-1)}
        >
          <RiArrowUpSLine className="size-6" />
        </Button>
        <Button
          variant="ghost"
          size="icon"
          className="-mr-2 size-11 text-muted-foreground disabled:opacity-35"
          aria-label={`${category.name}往後移`}
          disabled={sort.last || sort.busy}
          onClick={() => sort.onMove(1)}
        >
          <RiArrowDownSLine className="size-6" />
        </Button>
      </li>
    );
  }
  return (
    <li className="border-b last:border-b-0">
      <button
        type="button"
        className="-mx-4 flex h-16 w-[calc(100%+2rem)] items-center gap-3 px-4 text-left active:bg-muted"
        onClick={onOpen}
      >
        {body}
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

/** 分類頁：每個大類一張卡片，可以新增、設定、排序和封存小類（設計系統的 CategoryRow）。 */
export function CategoriesPage({ navigate }: { navigate: Navigate }) {
  const [groups, setGroups] = useState<ManagedGroup[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [sorting, setSorting] = useState(false);
  const [moving, setMoving] = useState(false);
  // 關掉面板時保留內容，滑出的動畫中標題才不會變成「新增小類」。
  const [editing, setEditing] = useState<Editing>({ category: null, groupId: 0 });
  const [open, setOpen] = useState(false);
  const edit = (next: Editing) => {
    setEditing(next);
    setOpen(true);
  };

  // 先顯示上次載入過的快取（離線時也看得到），再向 API 更新。
  const load = useCallback(() => {
    setError(null);
    return sync
      .cached("categories", fetchCategories, (body) => setGroups(body.groups))
      .catch((err: Error) => setError(err.message));
  }, []);
  useEffect(() => void load(), [load]);

  /** 改過之後直接向 API 讀，不先顯示快取裡改之前的樣子。 */
  const reload = () =>
    fetchCategories()
      .then((body) => setGroups(body.groups))
      .catch((err: Error) => setError(err.message));

  const archived = groups?.flatMap((g) => g.categories.filter((c) => c.archived).map((c) => ({ c, group: g.name }))) ?? [];

  /** 和前一個或後一個交換位置：position 是在大類裡沒封存的一般小類之間的位置。 */
  const move = async (listed: ManagedCategory[], index: number, delta: -1 | 1) => {
    setMoving(true);
    try {
      await updateCategory(listed[index].id, { position: index + delta });
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      await reload();
      setMoving(false);
    }
  };

  return (
    <main className="page flex flex-col gap-4 pb-[calc(24px+env(safe-area-inset-bottom))]">
      <header className="flex h-14 items-center gap-1 border-b-2 border-foreground">
        <Button variant="ghost" size="icon" className="-ml-2 size-11" aria-label="返回" onClick={() => navigate("/")}>
          <RiArrowLeftSLine className="size-6.5" />
        </Button>
        <h1 className="flex-1 text-center text-[22px] leading-7 font-semibold">分類</h1>
        {/* 和左邊的返回一樣寬，標題才會在正中間。 */}
        <Button
          variant="ghost"
          className="-mr-2 h-11 w-11 rounded-[12px] px-0 text-sm font-semibold text-primary"
          onClick={() => setSorting((s) => !s)}
        >
          {sorting ? "完成" : "排序"}
        </Button>
      </header>

      {error && <p className="text-sm text-destructive">{error}</p>}

      {groups?.map((g) => {
        const active = g.categories.filter((c) => !c.archived);
        const listed = active.filter((c) => !c.isSystem);
        return (
          <section key={g.id} className="flex flex-col gap-2">
            <h2 className="px-1 text-sm text-muted-foreground">{g.name}</h2>
            <PaperCard>
              <ul>
                {active.map((c) => {
                  const index = listed.indexOf(c);
                  return (
                    <CategoryRow
                      key={c.id}
                      category={c}
                      note={c.isSystem ? "系統小類・現金盤點的差額記在這裡" : undefined}
                      onOpen={() => edit({ category: c, groupId: g.id })}
                      // 系統小類一直排在最後，不能移動。
                      sort={
                        sorting && !c.isSystem
                          ? {
                              onMove: (delta) => void move(listed, index, delta),
                              first: index === 0,
                              last: index === listed.length - 1,
                              busy: moving,
                            }
                          : undefined
                      }
                    />
                  );
                })}
                {!sorting && <AddRow onAdd={() => edit({ category: null, groupId: g.id })} />}
              </ul>
            </PaperCard>
          </section>
        );
      })}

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
        groups={groups ?? []}
        category={editing.category}
        defaultGroupId={editing.groupId}
        onSaved={() => void reload()}
      />
    </main>
  );
}
