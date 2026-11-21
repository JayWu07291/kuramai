import type { Category } from "./accounts";
import type { CategoryIconCode } from "./category-style";
import { ApiError } from "./errors";
import type { CategoryKind } from "./transaction-kinds";

export type ManagedCategory = Category & { groupId: number; isSystem: boolean; archived: boolean; uses: number };

export type ManagedGroup = Category & { categories: ManagedCategory[] };

export type NewCategory = { type: CategoryKind; parentId: number; name: string; icon: CategoryIconCode; color: string };

export type CategoryPatch = {
  name?: string;
  parentId?: number;
  icon?: CategoryIconCode;
  color?: string;
  archived?: boolean;
};

export const fixedGroup = () => new ApiError(403, "FIXED_GROUP", "大類是固定的，不能新增、修改或刪除");
export const systemCategory = () =>
  new ApiError(403, "SYSTEM_CATEGORY", "系統小類記的是現金盤點和兌換的差額，不能封存或刪除");

const USAGE_DAYS = 90;

export async function categoryUses(db: D1Database): Promise<Map<number, number>> {
  const { results } = await db
    .prepare(
      `SELECT p.account_id, COUNT(*) AS uses
       FROM postings p
       JOIN transactions t ON t.id = p.tx_id
       JOIN accounts a ON a.id = p.account_id AND a.type IN ('expense', 'income')
       WHERE t.deleted_at IS NULL AND t.date >= date('now', ?)
       GROUP BY p.account_id`,
    )
    .bind(`-${USAGE_DAYS} days`)
    .all<{ account_id: number; uses: number }>();
  return new Map(results.map((r) => [r.account_id, r.uses]));
}

type Row = {
  id: number;
  type: CategoryKind;
  parent_id: number | null;
  is_group: number;
  is_system: number;
  name: string;
  icon: string | null;
  color: string | null;
  archived_at: string | null;
};

const SELECT = `SELECT id, type, parent_id, is_group, is_system, name, icon, color, archived_at FROM accounts`;

const managed = (r: Row, uses: Map<number, number>): ManagedCategory => ({
  id: r.id,
  name: r.name,
  icon: r.icon,
  color: r.color,
  groupId: r.parent_id ?? 0,
  isSystem: r.is_system === 1,
  archived: r.archived_at !== null,
  uses: uses.get(r.id) ?? 0,
});

export async function listCategories(db: D1Database): Promise<{ expenseGroups: ManagedGroup[]; incomeGroups: ManagedGroup[] }> {
  const [{ results }, uses] = await Promise.all([
    db.prepare(`${SELECT} WHERE type IN ('expense', 'income') ORDER BY sort_order, id`).all<Row>(),
    categoryUses(db),
  ]);
  const groups = (type: CategoryKind): ManagedGroup[] =>
    results
      .filter((r) => r.type === type && r.is_group)
      .map((g) => ({
        id: g.id,
        name: g.name,
        icon: g.icon,
        color: g.color,
        categories: results.filter((r) => r.parent_id === g.id).map((r) => managed(r, uses)),
      }));
  return { expenseGroups: groups("expense"), incomeGroups: groups("income") };
}

async function requireCategory(db: D1Database, id: number): Promise<ManagedCategory & { type: CategoryKind }> {
  const row = await db
    .prepare(`${SELECT} WHERE id = ? AND type IN ('expense', 'income') AND is_group = 0`)
    .bind(id)
    .first<Row>();
  if (!row) throw new ApiError(404, "NOT_FOUND", "找不到這個小類");
  return { ...managed(row, await categoryUses(db)), type: row.type };
}

async function assertGroup(db: D1Database, type: CategoryKind, id: number): Promise<void> {
  const row = await db.prepare("SELECT 1 FROM accounts WHERE id = ? AND type = ? AND is_group = 1").bind(id, type).first();
  if (!row) {
    const kind = type === "income" ? "收入" : "支出";
    throw new ApiError(400, "INVALID_GROUP", `${kind}小類必須放在一個${kind}大類底下`);
  }
}

async function assertNameFree(db: D1Database, type: CategoryKind, name: string, exceptId: number | null): Promise<void> {
  const row = await db
    .prepare("SELECT 1 FROM accounts WHERE type = ? AND is_group = 0 AND name = ? AND id IS NOT ?")
    .bind(type, name, exceptId)
    .first();
  if (row) throw new ApiError(409, "DUPLICATE_CATEGORY_NAME", `已經有叫「${name}」的小類`);
}

const appendTo = (db: D1Database, parentId: number) =>
  db.prepare("UPDATE accounts SET sort_order = sort_order + 1 WHERE parent_id = ? AND is_system = 1").bind(parentId);

const NEXT_SORT_ORDER = "(SELECT COALESCE(MAX(sort_order), 0) + 1 FROM accounts WHERE parent_id = ?1 AND is_system = 0)";

export async function createCategory(db: D1Database, input: NewCategory): Promise<ManagedCategory> {
  await assertGroup(db, input.type, input.parentId);
  await assertNameFree(db, input.type, input.name, null);
  const [, inserted] = await db.batch<{ id: number }>([
    appendTo(db, input.parentId),
    db
      .prepare(
        `INSERT INTO accounts (type, parent_id, name, icon, color, sort_order)
         VALUES (?2, ?1, ?3, ?4, ?5, ${NEXT_SORT_ORDER})
         RETURNING id`,
      )
      .bind(input.parentId, input.type, input.name, input.icon, input.color),
  ]);
  const id = inserted.results[0]?.id;
  if (id === undefined) throw new Error(`小類 ${input.name} 寫入失敗`);
  return requireCategory(db, id);
}

export async function updateCategory(db: D1Database, id: number, patch: CategoryPatch): Promise<ManagedCategory> {
  const current = await requireCategory(db, id);
  if (patch.archived && current.isSystem) throw systemCategory();
  if (patch.parentId !== undefined) await assertGroup(db, current.type, patch.parentId);
  if (patch.name !== undefined) await assertNameFree(db, current.type, patch.name, id);

  const archiving = patch.archived !== undefined && patch.archived !== current.archived;
  const moved = patch.parentId !== undefined && patch.parentId !== current.groupId;
  const parentId = patch.parentId ?? current.groupId;
  await db.batch([
    ...(moved && !current.isSystem ? [appendTo(db, parentId)] : []),
    db
      .prepare(
        `UPDATE accounts SET name = COALESCE(?2, name), icon = COALESCE(?3, icon), color = COALESCE(?4, color),
                parent_id = ?1, sort_order = CASE WHEN ?5 THEN ${NEXT_SORT_ORDER} ELSE sort_order END,
                archived_at = CASE WHEN ?6 THEN ?7 ELSE archived_at END
         WHERE id = ?8`,
      )
      .bind(
        parentId, patch.name ?? null, patch.icon ?? null, patch.color ?? null, moved && !current.isSystem ? 1 : 0,
        archiving ? 1 : 0, patch.archived ? new Date().toISOString() : null, id,
      ),
  ]);
  return requireCategory(db, id);
}

export async function categoryKind(db: D1Database, id: number): Promise<"group" | "category" | null> {
  const row = await db
    .prepare("SELECT is_group FROM accounts WHERE id = ? AND type IN ('expense', 'income')")
    .bind(id)
    .first<Row>();
  if (!row) return null;
  return row.is_group ? "group" : "category";
}

export async function deleteAccount(db: D1Database, id: number): Promise<never> {
  const row = await db.prepare("SELECT is_group, is_system FROM accounts WHERE id = ?").bind(id).first<Row>();
  if (!row) throw new ApiError(404, "NOT_FOUND", "找不到這個帳戶");
  if (row.is_group) throw fixedGroup();
  if (row.is_system) throw systemCategory();
  throw new ApiError(409, "ARCHIVE_INSTEAD", "帳戶不能刪除，不再使用時請改用封存");
}
