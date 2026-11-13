import { readWithVersion } from "./settings";
import { fromDb, POSTINGS, selectAll, type Table, TABLES, TRANSACTIONS } from "./tables";
import { withPostings } from "./transactions";

/**
 * 全部輸入和全部結果：tables.ts 描述的每張資料表的全部列，各自依描述的 readAll 排序。
 * 交易含軟刪除的交易（deleted_at 有值），分錄放進所屬的交易。格式見 `api-examples/export-200.json`。
 * Windows APP 的重算比對、每天的加密備份、完整 JSON 匯出都用它（#138、#124）。
 * 不由送出寫入的資料表（NOT_WRITTEN_BY_COMMIT：送出編號、帳本版本號的那一列）不是帳本的資料，不在其中。
 * 帳本版本號和全部資料表在同一個 batch 讀：讀到的版本號一定對應這份資料。
 * 分錄、稽核紀錄不帶 D1 的列 id：陣列的順序就是寫入的順序。
 */
export async function readExport(db: D1Database) {
  const { ledgerVersion, results } = await readWithVersion(
    db,
    TABLES.map((t) => selectAll(db, t)),
  );
  const resultOf = (t: Table) => results[TABLES.indexOf(t as (typeof TABLES)[number])];
  // 分錄不是獨立的清單：放進所屬的交易。
  const nested = new Set<Table>([TRANSACTIONS, POSTINGS]);
  const tables = Object.fromEntries(TABLES.filter((t) => !nested.has(t)).map((t) => [t.name, fromDb(t, resultOf(t).results)]));
  return {
    ledgerVersion,
    transactions: withPostings(resultOf(TRANSACTIONS), resultOf(POSTINGS)),
    ...tables,
  };
}
