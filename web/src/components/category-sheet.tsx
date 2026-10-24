import { type FormEvent, type ReactNode, useEffect, useRef, useState } from "react";
import { cn } from "cn";
import { toast } from "sonner";
import { type Category, type CategoryKind, createCategory, type ManagedCategory, updateCategory } from "../api";
import { CategoryIcon, iconOf } from "../icons";
import { CATEGORY_COLORS, CATEGORY_ICONS, type CategoryIconCode, isCategoryIcon } from "../../../worker/src/category-style";
import { ChoiceToggle, PaperInput, Sheet, SheetAction } from "@/components/paper";
import { Button } from "@/components/ui/button";
import { ToggleGroup } from "@/components/ui/toggle-group";

/** 面板裡的一組：14px 的標題在上，選項在下，組內 8px。 */
function Group({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-2">
      <span className="text-sm text-muted-foreground">{label}</span>
      {children}
    </div>
  );
}

/** 小類顏色：正圓色塊，選中時外面一圈墨藍框（正圓不用平滑圓角，CSS 的框不會被裁掉）。點擊區 44px 高。 */
function ColorPicker({ value, onChange }: { value: string; onChange: (color: string) => void }) {
  return (
    <div className="grid grid-cols-10" role="radiogroup" aria-label="顏色">
      {CATEGORY_COLORS.map((color) => (
        <button
          key={color}
          type="button"
          role="radio"
          aria-checked={value === color}
          aria-label={color}
          className="grid h-11 place-items-center"
          onClick={() => onChange(color)}
        >
          <span
            className={cn(
              "size-7 rounded-full",
              value === color && "ring-2 ring-primary ring-offset-2 ring-offset-secondary",
            )}
            // 小類顏色是使用者的資料，不屬於主題。
            style={{ background: color }}
          />
        </button>
      ))}
    </div>
  );
}

/** 小類或大類的圖示不在可選的圖示裡（例如沒有圖示）時，預先選「其他」的圖示。 */
const asIcon = (icon: string | null): CategoryIconCode => (isCategoryIcon(icon) ? icon : "ellipsis");

/**
 * 新增小類（category 是 null）或小類設定：名稱、大類、顏色、圖示；設定時最下面可以封存。
 * 圖示格固定 4 列高、裡面捲動，換大類或顏色時面板高度不變。
 */
export function CategorySheet({ open, onClose, kind, groups, category, defaultGroupId, onSaved }: {
  open: boolean;
  /** 支出或收入：新增的小類放在這個種類的大類底下。 */
  kind: CategoryKind;
  onClose: () => void;
  /** 這個種類可以放小類的大類，依排序。 */
  groups: Category[];
  category: ManagedCategory | null;
  /** 新增時預設的大類。 */
  defaultGroupId: number;
  onSaved: (category: ManagedCategory) => void;
}) {
  const [name, setName] = useState("");
  const [groupId, setGroupId] = useState(defaultGroupId);
  const [color, setColor] = useState<string>(CATEGORY_COLORS[0]);
  const [icon, setIcon] = useState<CategoryIconCode>("ellipsis");
  const [busy, setBusy] = useState(false);
  const iconGrid = useRef<HTMLDivElement>(null);

  // 只在打開時帶入：面板開著時重新載入了分類，也不蓋掉正在填的內容。
  useEffect(() => {
    if (!open) return;
    const group = groups.find((g) => g.id === (category?.groupId ?? defaultGroupId));
    setName(category?.name ?? "");
    setGroupId(group?.id ?? groups[0]?.id ?? 0);
    // 新增時先用大類的顏色和圖示，通常就是想要的。
    setColor(category?.color ?? group?.color ?? CATEGORY_COLORS[0]);
    const initialIcon = asIcon(category?.icon ?? group?.icon ?? null);
    setIcon(initialIcon);
    // 把圖示格捲到目前的圖示，排在後面的圖示也看得到選了哪一個。
    const frame = requestAnimationFrame(() => {
      const grid = iconGrid.current;
      const cell = grid?.querySelector(`[aria-label="${initialIcon}"]`);
      if (grid && cell) grid.scrollTop += cell.getBoundingClientRect().top - grid.getBoundingClientRect().top;
    });
    return () => cancelAnimationFrame(frame);
  }, [open]);

  /** 新增時換大類：顏色和圖示還是原本大類的預設值時，跟著換成新大類的。 */
  const changeGroup = (id: number) => {
    const from = groups.find((g) => g.id === groupId);
    const to = groups.find((g) => g.id === id);
    setGroupId(id);
    if (category || !to) return;
    if (color === from?.color && to.color) setColor(to.color);
    if (icon === asIcon(from?.icon ?? null)) setIcon(asIcon(to.icon));
  };

  const run = async (work: () => Promise<{ saved: ManagedCategory; message: string }>) => {
    setBusy(true);
    try {
      const { saved, message } = await work();
      toast(message);
      onSaved(saved);
      onClose();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const trimmed = name.trim();
    void run(async () => {
      if (!category) {
        const saved = await createCategory({ type: kind, parentId: groupId, name: trimmed, icon, color });
        return { saved, message: `新增了「${saved.name}」` };
      }
      // 只送改過的欄位：搬到別的大類時伺服器把它排在新大類的最後。
      const saved = await updateCategory(category.id, {
        ...(trimmed !== category.name && { name: trimmed }),
        ...(groupId !== category.groupId && { parentId: groupId }),
        ...(icon !== category.icon && { icon }),
        ...(color !== category.color && { color }),
      });
      return { saved, message: "已儲存" };
    });
  };

  const toggleArchived = () => {
    if (!category) return;
    const archived = !category.archived;
    void run(async () => ({
      saved: await updateCategory(category.id, { archived }),
      message: archived ? `封存了「${category.name}」` : `「${category.name}」取消封存`,
    }));
  };

  const formId = category ? "category-settings" : "new-category";
  const archiveNote = category?.isSystem
    ? "系統小類：現金盤點的差額記在這裡，不能封存"
    : category?.archived
      ? "取消封存後，記帳頁又可以選這個小類"
      : "封存後記帳頁不能再選這個小類，舊交易照常顯示";

  return (
    <Sheet
      open={open}
      onClose={onClose}
      title={category ? "小類設定" : "新增小類"}
      action={
        <SheetAction type="submit" form={formId} disabled={busy || name.trim() === ""}>
          {category ? "儲存" : "新增"}
        </SheetAction>
      }
    >
      <form id={formId} className="flex flex-col gap-5" onSubmit={submit}>
        <div className="flex items-center gap-3">
          <CategoryIcon icon={icon} color={color} />
          <PaperInput
            className="flex-1"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder={kind === "income" ? "例如：二手拍賣" : "例如：早午餐"}
            aria-label="名稱"
            maxLength={12}
          />
        </div>

        <Group label="大類">
          <ToggleGroup
            spacing={1.5}
            aria-label="大類"
            className="flex-wrap"
            value={[String(groupId)]}
            onValueChange={(v) => v.length > 0 && changeGroup(Number(v[0]))}
          >
            {groups.map((g) => (
              <ChoiceToggle key={g.id} value={String(g.id)} on={g.id === groupId} tall>{g.name}</ChoiceToggle>
            ))}
          </ToggleGroup>
        </Group>

        <Group label="顏色">
          <ColorPicker value={color} onChange={setColor} />
        </Group>

        <Group label="圖示">
          <div ref={iconGrid} className="h-[194px] overflow-y-auto">
            <ToggleGroup
              spacing={1.5}
              aria-label="圖示"
              className="grid w-full grid-cols-7"
              value={[icon]}
              onValueChange={(v) => v.length > 0 && setIcon(v[0] as CategoryIconCode)}
            >
              {CATEGORY_ICONS.map((code) => {
                const Icon = iconOf(code);
                return (
                  <ChoiceToggle key={code} value={code} on={code === icon} label={code} tall>
                    <Icon className="size-5.5" />
                  </ChoiceToggle>
                );
              })}
            </ToggleGroup>
          </div>
        </Group>
      </form>

      {category && (
        <div className="flex flex-col gap-2 pt-2">
          <Button
            variant="ghost"
            disabled={busy || category.isSystem}
            className={cn(
              "h-11 rounded-[12px] bg-card text-sm font-normal hover:bg-card disabled:opacity-35",
              !category.archived && "text-destructive",
            )}
            onClick={toggleArchived}
          >
            {category.archived ? "取消封存" : "封存這個小類"}
          </Button>
          <p className="text-xs text-muted-foreground">{archiveNote}</p>
        </div>
      )}
    </Sheet>
  );
}
