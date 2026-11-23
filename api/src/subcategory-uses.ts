import { readWithVersion } from "./settings";

const COUNTS = `
SELECT json_extract(t.input, '$.subcategoryId') AS subcategory_id, COUNT(*) AS count
FROM transactions t
WHERE t.deleted_at IS NULL AND t.kind IN ('expense', 'income') AND t.date >= ?1
GROUP BY 1`;

type CountRow = { subcategory_id: string; count: number };

export async function readSubcategoryUses(db: D1Database, since: string) {
  const { ledgerVersion, results } = await readWithVersion(db, [db.prepare(COUNTS).bind(since)]);
  const rows = results[0].results as CountRow[];
  return { ledgerVersion, counts: Object.fromEntries(rows.map((r) => [r.subcategory_id, r.count])) };
}
