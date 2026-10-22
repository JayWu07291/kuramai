import { ApiError } from "./errors";

export type Tag = { id: number; name: string };

/** 所有標籤：「非必要」在第一個，其餘依新增的先後。 */
export async function listTags(db: D1Database): Promise<Tag[]> {
  const { results } = await db.prepare("SELECT id, name FROM tags ORDER BY sort_order, id").all<Tag>();
  return results;
}

/** 新增標籤。同名的標籤已經存在時回傳那一個（created = false），不會新增第二個。 */
export async function createTag(db: D1Database, name: string): Promise<{ tag: Tag; created: boolean }> {
  const inserted = await db
    .prepare(
      `INSERT INTO tags (name, sort_order, created_at) VALUES (?, 1, ?)
       ON CONFLICT (name) DO NOTHING
       RETURNING id, name`,
    )
    .bind(name, new Date().toISOString())
    .first<Tag>();
  if (inserted) return { tag: inserted, created: true };

  const existing = await db.prepare("SELECT id, name FROM tags WHERE name = ?").bind(name).first<Tag>();
  if (!existing) throw new Error(`標籤 ${name} 寫入失敗`);
  return { tag: existing, created: false };
}

/** 交易上貼的標籤都必須存在。 */
export async function assertTagsExist(db: D1Database, ids: number[]): Promise<void> {
  if (ids.length === 0) return;
  const row = await db
    .prepare(`SELECT COUNT(*) AS n FROM tags WHERE id IN (${ids.map(() => "?").join(", ")})`)
    .bind(...ids)
    .first<{ n: number }>();
  if (row?.n !== ids.length) throw new ApiError(400, "INVALID_TAG", "有標籤不存在");
}

/** 多筆交易各自貼的標籤，順序和 listTags 一樣。 */
export async function tagsOfTransactions(db: D1Database, txIds: string[]): Promise<Map<string, Tag[]>> {
  const byTx = new Map<string, Tag[]>(txIds.map((id) => [id, []]));
  if (txIds.length === 0) return byTx;
  const { results } = await db
    .prepare(
      `SELECT tt.tx_id, t.id, t.name
       FROM transaction_tags tt
       JOIN tags t ON t.id = tt.tag_id
       WHERE tt.tx_id IN (SELECT value FROM json_each(?))
       ORDER BY t.sort_order, t.id`,
    )
    .bind(JSON.stringify(txIds))
    .all<Tag & { tx_id: string }>();
  for (const r of results) byTx.get(r.tx_id)?.push({ id: r.id, name: r.name });
  return byTx;
}
