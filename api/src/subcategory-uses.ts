import { readWithVersion } from "./settings";

const USES = `
SELECT json_extract(t.input, '$.subcategoryId') AS subcategory_id, COUNT(*) AS count, MAX(t.created_at) AS last_created_at
FROM transactions t
WHERE t.deleted_at IS NULL AND t.kind IN ('expense', 'income')
GROUP BY 1`;

type UseRow = { subcategory_id: string; count: number; last_created_at: string };

export async function readSubcategoryUses(db: D1Database) {
  const { ledgerVersion, results } = await readWithVersion(db, [db.prepare(USES)]);
  const rows = results[0].results as UseRow[];
  return {
    ledgerVersion,
    counts: Object.fromEntries(rows.map((r) => [r.subcategory_id, r.count])),
    last_created_at: Object.fromEntries(rows.map((r) => [r.subcategory_id, r.last_created_at])),
  };
}
