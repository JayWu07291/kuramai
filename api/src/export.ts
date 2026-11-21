import { readWithVersion } from "./settings";
import { fromDb, POSTINGS, selectAll, type Table, TABLES, TRANSACTIONS } from "./tables";
import { withPostings } from "./transactions";

export async function readExport(db: D1Database) {
  const { ledgerVersion, results } = await readWithVersion(
    db,
    TABLES.map((t) => selectAll(db, t)),
  );
  const resultOf = (t: Table) => results[TABLES.indexOf(t as (typeof TABLES)[number])];
  const nested = new Set<Table>([TRANSACTIONS, POSTINGS]);
  const tables = Object.fromEntries(TABLES.filter((t) => !nested.has(t)).map((t) => [t.name, fromDb(t, resultOf(t).results)]));
  return {
    ledgerVersion,
    transactions: withPostings(resultOf(TRANSACTIONS), resultOf(POSTINGS)),
    ...tables,
  };
}
