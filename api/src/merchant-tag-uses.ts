import { readWithVersion } from "./settings";

const MERCHANT_USES = `
SELECT t.merchant_id AS id, COUNT(*) AS count, MAX(t.created_at) AS last_created_at
FROM transactions t
WHERE t.deleted_at IS NULL AND t.merchant_id IS NOT NULL
GROUP BY 1`;

const TAG_USES = `
SELECT tag.value AS id, COUNT(*) AS count, MAX(t.created_at) AS last_created_at
FROM transactions t, json_each(t.input, '$.tagIds') tag
WHERE t.deleted_at IS NULL
GROUP BY 1`;

type UseRow = { id: string; count: number; last_created_at: string };

const usesOf = (rows: UseRow[]) => ({
  counts: Object.fromEntries(rows.map((r) => [r.id, r.count])),
  last_created_at: Object.fromEntries(rows.map((r) => [r.id, r.last_created_at])),
});

export async function readMerchantTagUses(db: D1Database) {
  const { ledgerVersion, results } = await readWithVersion(db, [db.prepare(MERCHANT_USES), db.prepare(TAG_USES)]);
  return {
    ledgerVersion,
    merchants: usesOf(results[0].results as UseRow[]),
    tags: usesOf(results[1].results as UseRow[]),
  };
}
