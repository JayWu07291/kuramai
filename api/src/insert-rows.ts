/** D1 每個語句最多綁 100 個參數。 */
export const MAX_PARAMS = 100;

/**
 * 多列 INSERT 的語句：`head VALUES (?, …), (?, …) tail`。
 * 每個語句最多 MAX_PARAMS 個參數，列多時拆成多個語句。呼叫的一方把它們放在同一個 batch：任何一列失敗時整批不寫入。
 * head 是 `INSERT INTO 資料表 (欄位, …)`，tail 例如 `ON CONFLICT … DO UPDATE …`。每一列的值依 head 的欄位順序。
 */
export function insertRows(db: D1Database, head: string, rows: unknown[][], tail = ""): D1PreparedStatement[] {
  if (rows.length === 0) return [];
  const width = rows[0].length;
  const perStatement = Math.floor(MAX_PARAMS / width);
  const placeholders = `(${Array(width).fill("?").join(", ")})`;
  const statements: D1PreparedStatement[] = [];
  for (let i = 0; i < rows.length; i += perStatement) {
    const chunk = rows.slice(i, i + perStatement);
    const sql = `${head} VALUES ${chunk.map(() => placeholders).join(", ")} ${tail}`;
    statements.push(db.prepare(sql).bind(...chunk.flat()));
  }
  return statements;
}
