import type { Category } from "./accounts";
import type { CategoryIconCode } from "./category-style";
import { ApiError } from "./errors";

/** 分類管理的一個小類：包含封存的和系統小類。 */
export type ManagedCategory = Category & { groupId: number; isSystem: boolean; archived: boolean };

export type ManagedGroup = Category & { categories: ManagedCategory[] };

export type NewCategory = { parentId: number; name: string; icon: CategoryIconCode; color: string };

/** position 是在大類裡沒有封存的一般小類之間的位置，從 0 開始。 */
export type CategoryPatch = {
  name?: string;
  parentId?: number;
  icon?: CategoryIconCode;
  color?: string;
  archived?: boolean;
  position?: number;
};

export const fixedGroup = () => new ApiError(403, "FIXED_GROUP", "大類是固定的，不能新增、修改或刪除");
export const systemCategory = () =>
  new ApiError(403, "SYSTEM_CATEGORY", "「未記錄的現金支出」是系統小類，現金盤點的差額記在這裡，不能封存或刪除");

type Row = {
  id: number;
  parent_id: number | null;
  is_group: number;
  is_system: number;
  name: string;
  icon: string | null;
  color: string | null;
  archived_at: string | null;
};

const SELECT = `SELECT id, parent_id, is_group, is_system, name, icon, color, archived_at FROM accounts`;

const managed = (r: Row): ManagedCategory => ({
  id: r.id,
  name: r.name,
  icon: r.icon,
  color: r.color,
  groupId: r.parent_id ?? 0,
  isSystem: r.is_system === 1,
  archived: r.archived_at !== null,
});

/** 分類管理：每個大類和底下所有小類（包含封存的），依排序。 */
export async function listCategories(db: D1Database): Promise<{ groups: ManagedGroup[] }> {
  const { results } = await db.prepare(`${SELECT} WHERE type = 'expense' ORDER BY sort_order, id`).all<Row>();
  return {
    groups: results
      .filter((r) => r.is_group)
      .map((g) => ({
        id: g.id,
        name: g.name,
        icon: g.icon,
        color: g.color,
        categories: results.filter((r) => r.parent_id === g.id).map(managed),
      })),
  };
}

async function requireCategory(db: D1Database, id: number): Promise<ManagedCategory> {
  const row = await db.prepare(`${SELECT} WHERE id = ? AND type = 'expense' AND is_group = 0`).bind(id).first<Row>();
  if (!row) throw new ApiError(404, "NOT_FOUND", "找不到這個小類");
  return managed(row);
}

async function assertGroup(db: D1Database, id: number): Promise<void> {
  const row = await db.prepare("SELECT 1 FROM accounts WHERE id = ? AND type = 'expense' AND is_group = 1").bind(id).first();
  if (!row) throw new ApiError(400, "INVALID_GROUP", "小類必須放在一個大類底下");
}

/** 支出小類的名稱不能重複（包含封存的、不同大類的）：記帳頁的圖示格不分大類，同名就分不出來。 */
async function assertNameFree(db: D1Database, name: string, exceptId: number | null): Promise<void> {
  const row = await db
    .prepare("SELECT 1 FROM accounts WHERE type = 'expense' AND is_group = 0 AND name = ? AND id IS NOT ?")
    .bind(name, exceptId)
    .first();
  if (row) throw new ApiError(409, "DUPLICATE_CATEGORY_NAME", `已經有叫「${name}」的小類`);
}

/**
 * 把小類排到大類裡的 position，並重新編號整個大類的排序。沒帶 position 時排在最後。
 * 封存的和系統小類不在記帳頁的圖示格裡，接在一般小類後面，維持原本的先後；系統小類一直排在最後。
 */
async function reorder(
  db: D1Database,
  category: ManagedCategory,
  parentId: number,
  position: number | null,
): Promise<D1PreparedStatement[]> {
  const { results } = await db
    .prepare(`${SELECT} WHERE parent_id = ? AND id <> ? ORDER BY sort_order, id`)
    .bind(parentId, category.id)
    .all<Row>();
  const ids = (keep: (r: Row) => boolean) => results.filter(keep).map((r) => r.id);
  const active = ids((r) => r.archived_at === null && r.is_system === 0);
  const archived = ids((r) => r.archived_at !== null && r.is_system === 0);
  const system = ids((r) => r.is_system === 1);
  if (category.isSystem) system.push(category.id);
  else if (category.archived) archived.push(category.id);
  else active.splice(Math.min(position ?? active.length, active.length), 0, category.id);
  return [...active, ...archived, ...system].map((id, i) =>
    db.prepare("UPDATE accounts SET sort_order = ? WHERE id = ?").bind(i + 1, id),
  );
}

/** 新增小類，排在大類裡一般小類的最後（系統小類之前）。 */
export async function createCategory(db: D1Database, input: NewCategory): Promise<ManagedCategory> {
  await assertGroup(db, input.parentId);
  await assertNameFree(db, input.name, null);
  // 同一個 batch 裡先把系統小類往後挪一位，新的小類接在其他小類後面，系統小類仍然排最後。
  const [, inserted] = await db.batch<{ id: number }>([
    db.prepare("UPDATE accounts SET sort_order = sort_order + 1 WHERE parent_id = ? AND is_system = 1").bind(input.parentId),
    db
      .prepare(
        `INSERT INTO accounts (type, parent_id, name, icon, color, sort_order)
         SELECT 'expense', ?1, ?2, ?3, ?4, COALESCE(MAX(sort_order), 0) + 1
         FROM accounts WHERE parent_id = ?1 AND is_system = 0
         RETURNING id`,
      )
      .bind(input.parentId, input.name, input.icon, input.color),
  ]);
  const id = inserted.results[0]?.id;
  if (id === undefined) throw new Error(`小類 ${input.name} 寫入失敗`);
  return requireCategory(db, id);
}

/**
 * 改名、換圖示和顏色、搬到別的大類、調整順序、封存或取消封存。
 * 交易記在小類上，月份彙總也是依小類記的，所以搬到別的大類不影響舊交易和彙總。
 */
export async function updateCategory(db: D1Database, id: number, patch: CategoryPatch): Promise<ManagedCategory> {
  const current = await requireCategory(db, id);
  if (patch.archived && current.isSystem) throw systemCategory();
  if (patch.parentId !== undefined) await assertGroup(db, patch.parentId);
  if (patch.name !== undefined) await assertNameFree(db, patch.name, id);

  const archiving = patch.archived !== undefined && patch.archived !== current.archived;
  const next = { ...current, archived: patch.archived ?? current.archived };
  const parentId = patch.parentId ?? current.groupId;
  const moved = parentId !== current.groupId;
  await db.batch([
    db
      .prepare(
        `UPDATE accounts SET name = COALESCE(?2, name), icon = COALESCE(?3, icon), color = COALESCE(?4, color),
                parent_id = ?5, archived_at = CASE WHEN ?6 THEN ?7 ELSE archived_at END
         WHERE id = ?1`,
      )
      .bind(
        id, patch.name ?? null, patch.icon ?? null, patch.color ?? null, parentId,
        archiving ? 1 : 0, patch.archived ? new Date().toISOString() : null,
      ),
    // 封存的排到一般小類後面；取消封存的排回大類裡一般小類的最後。
    ...(moved || archiving || patch.position !== undefined
      ? await reorder(db, next, parentId, patch.position ?? null)
      : []),
  ]);
  return requireCategory(db, id);
}

/** 這個帳戶是大類、支出小類，還是別的（付款帳戶、收入小類，或不存在）。 */
export async function expenseKind(db: D1Database, id: number): Promise<"group" | "category" | null> {
  const row = await db.prepare("SELECT is_group FROM accounts WHERE id = ? AND type = 'expense'").bind(id).first<Row>();
  if (!row) return null;
  return row.is_group ? "group" : "category";
}

/** 帳戶一律不能刪除：大類是固定的，系統小類由系統使用，其他的改用封存，舊交易才照常顯示。 */
export async function deleteAccount(db: D1Database, id: number): Promise<never> {
  const row = await db.prepare("SELECT is_group, is_system FROM accounts WHERE id = ?").bind(id).first<Row>();
  if (!row) throw new ApiError(404, "NOT_FOUND", "找不到這個帳戶");
  if (row.is_group) throw fixedGroup();
  if (row.is_system) throw systemCategory();
  throw new ApiError(409, "ARCHIVE_INSTEAD", "帳戶不能刪除，不再使用時請改用封存");
}
