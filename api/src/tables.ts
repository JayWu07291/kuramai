// 資料表描述：送出寫入的每張資料表只在這裡寫 1 份欄位清單。
// 格式檢查（validation.ts）、寫入的 SQL 和參數順序（commit.ts）、讀取的欄位、匯出的資料表清單和 TS 的列型別都從這裡產生。
// 新增欄位時只改這裡和 migration；test/tables.test.ts 比對這裡和 migration 套用後的欄位。

export type Check = (value: unknown) => boolean;

/** `YYYY-MM`，月份是 01～12。 */
export const MONTH = /^\d{4}-(0[1-9]|1[0-2])$/;

const isString: Check = (v) => typeof v === "string";
export const isNonEmpty: Check = (v) => typeof v === "string" && v.length > 0;
export const isInteger: Check = (v) => Number.isSafeInteger(v);
const isNumber: Check = (v) => typeof v === "number" && Number.isFinite(v);
const isBoolean: Check = (v) => typeof v === "boolean";
const isDate: Check = (v) => typeof v === "string" && /^\d{4}-\d{2}-\d{2}$/.test(v);

/** 一個欄位：送來的值的格式檢查，和寫進 D1、從 D1 讀回時的轉換。T 是送出和回應中的型別。 */
export type Column<T> = { check: Check; toDb: (value: T) => unknown; fromDb: (value: unknown) => T };

const column = <T>(check: Check): Column<T> => ({ check, toDb: (v) => v, fromDb: (v) => v as T });

const text = column<string>(isString);
const nonEmpty = column<string>(isNonEmpty);
const date = column<string>(isDate);
const integer = column<number>(isInteger);
const real = column<number>(isNumber);
/** D1 沒有布林，存成 0／1。 */
const boolean: Column<boolean> = { check: isBoolean, toDb: (b) => (b ? 1 : 0), fromDb: (v) => v === 1 };

type JsonObject = Record<string, unknown>;
/**
 * JSON 物件，D1 存成字串。送來的值只檢查是物件，內容由 Go 規則套件負責。
 * 欄位加入前存的列在 D1 是 NULL，讀回 null；送出不接受 null。
 */
const jsonObject: Column<JsonObject | null> = {
  check: (v) => typeof v === "object" && v !== null && !Array.isArray(v),
  toDb: (v) => JSON.stringify(v),
  fromDb: (v) => (v === null ? null : (JSON.parse(v as string) as JsonObject)),
};

const nullable = <T>(c: Column<T>): Column<T | null> => ({
  check: (v) => v === null || c.check(v),
  toDb: (v) => (v === null ? null : c.toDb(v)),
  fromDb: (v) => (v === null ? null : c.fromDb(v)),
});

// Column<T> 對 T 不變（toDb 收 T、fromDb 回 T），只有 any 能同時接受每一種欄位。
type Columns = Record<string, Column<any>>;

/** 欄位描述對應的列型別。 */
export type RowOf<C extends Columns> = { [K in keyof C]: C[K] extends Column<infer T> ? T : never };

/**
 * 寫入方式，只有 3 種：
 * - append：只新增。
 * - upsert：依 key 新增或覆寫。key 相同的列在同一次送出不能出現 2 次。conflict 是 key 對應的 UNIQUE 索引的寫法，預設是 key 的欄位。
 * - replaceByTransaction：依 key 的交易整組取代：先刪掉這些交易的舊列，再寫入送來的。
 *   「這些交易」是送來的列的交易，加上呼叫方傳入的 groups：送來 0 列的交易（例如差額是 0 的現金盤點）也整組換成 0 列。
 */
type Write<K extends string = string> =
  | { mode: "append" }
  | { mode: "upsert"; key: readonly K[]; conflict?: string }
  | { mode: "replaceByTransaction"; key: K };

export type Table<N extends string = string, C extends Columns = Columns, R extends Columns = Columns> = {
  /** 資料表的名稱，也是送出的 rows 和匯出中的 key。 */
  name: N;
  /** 送出寫入的欄位，依這個順序寫入和讀取。 */
  columns: C;
  /** 只由 Worker 寫、讀取時放在 columns 後面的欄位，例如交易的版本。 */
  readOnly: R;
  /** D1 的列 id（INTEGER PRIMARY KEY）：不送、不讀，只用來排序。 */
  rowId?: string;
  write: Write;
  /** 連帶交易可寫的欄位：連帶交易的列只 UPDATE 這些欄位，其他欄位、版本和 updated_at 不變。只有交易列有。 */
  cascade?: readonly string[];
  /** 讀全部列時 FROM 後面接的 SQL（資料表的別名是 t），通常是 ORDER BY。 */
  readAll: string;
};

/** 建立描述。key 只能是 columns 的欄位，在這裡檢查：Table 的 write 用 string，每張資料表才都能當成 Table 傳。 */
const table = <const N extends string, C extends Columns, R extends Columns = Record<never, never>>(
  t: Omit<Table<N, C, R>, "readOnly" | "write"> & { readOnly?: R; write: Write<keyof C & string> },
): Table<N, C, R> => ({ ...t, readOnly: t.readOnly ?? ({} as R) });

export const PAYMENT_ACCOUNTS = table({
  name: "payment_accounts",
  columns: {
    id: nonEmpty,
    name: nonEmpty,
    currency: nonEmpty,
    is_cash: boolean,
    icon: nullable(nonEmpty),
    sort_order: integer,
    archived: boolean,
  },
  write: { mode: "upsert", key: ["id"] },
  // 全部付款帳戶（包含封存的），依順序。
  readAll: "ORDER BY t.sort_order, t.id",
});

export const CATEGORIES = table({
  name: "categories",
  columns: {
    id: nonEmpty,
    kind: nonEmpty,
    name: nonEmpty,
    icon: nullable(nonEmpty),
    color: nullable(nonEmpty),
    sort_order: integer,
    archived: boolean,
  },
  write: { mode: "upsert", key: ["id"] },
  // 全部主類別（包含封存的）：支出在前、收入在後，各自依順序。
  readAll: "ORDER BY t.kind, t.sort_order, t.id",
});

export const SUBCATEGORIES = table({
  name: "subcategories",
  columns: {
    id: nonEmpty,
    category_id: nonEmpty,
    name: nonEmpty,
    icon: nullable(nonEmpty),
    color: nullable(nonEmpty),
    sort_order: integer,
    is_system: boolean,
    archived: boolean,
  },
  write: { mode: "upsert", key: ["id"] },
  // 全部子類別（包含封存的和系統子類別）：依主類別的順序，再依自己的順序。
  readAll: "JOIN categories c ON c.id = t.category_id ORDER BY c.kind, c.sort_order, c.id, t.sort_order, t.id",
});

export const TAGS = table({
  name: "tags",
  columns: { id: nonEmpty, name: nonEmpty, sort_order: integer },
  write: { mode: "upsert", key: ["id"] },
  readAll: "ORDER BY t.sort_order, t.id",
});

/** 品項偏好依（子類別, 品項）upsert。 */
export const ITEM_PREFERENCES = table({
  name: "item_preferences",
  columns: { subcategory_id: nonEmpty, item: nonEmpty, hidden: boolean, updated_at: nonEmpty },
  write: { mode: "upsert", key: ["subcategory_id", "item"] },
  readAll: "ORDER BY t.subcategory_id, t.item",
});

/** 店家依 id upsert。last_ 開頭的欄位是自動帶入的偏好，由 Go 規則套件算出。 */
export const MERCHANTS = table({
  name: "merchants",
  columns: {
    id: nonEmpty,
    name: nonEmpty,
    last_subcategory_id: nullable(nonEmpty),
    last_payment_account_id: nullable(nonEmpty),
    last_item: nullable(nonEmpty),
  },
  write: { mode: "upsert", key: ["id"] },
  // 全部店家和自動帶入的偏好，依名稱。
  readAll: "ORDER BY t.name, t.id",
});

/**
 * 交易。key 是 id，但送出不用一般的 upsert：新增、修改用哪一個語句、版本怎麼變由 commit.ts 的流程決定，
 * 語句的欄位清單和參數順序從這裡產生（insertStatements、updateStatement）。
 */
export const TRANSACTIONS = table({
  name: "transactions",
  columns: {
    id: nonEmpty,
    kind: nonEmpty,
    date: date,
    item: text,
    merchant_id: nullable(nonEmpty),
    note: nullable(text),
    payment_method: nullable(nonEmpty),
    created_at: nonEmpty,
    updated_at: nonEmpty,
    deleted_at: nullable(nonEmpty),
    /** 現金盤點的實際金額，其他交易是 null。 */
    actual_amount: nullable(integer),
    /** 輸入：交易種類和完整的 Entry（ADR-0013）。上面的 kind 到 actual_amount 是從它算出的結果，給篩選和列表用。 */
    input: jsonObject,
    /** 待補算：交易需要市場匯率，輸入裡沒有。GET /api/estimate-transactions 照它篩選。 */
    pending_fill: boolean,
  },
  cascade: ["input", "pending_fill"],
  /** 新增時是 1，只有成為目標交易時加 1。 */
  readOnly: { version: integer },
  write: { mode: "upsert", key: ["id"] },
  readAll: "ORDER BY t.date DESC, t.created_at DESC, t.id",
});

/** 分錄：Go 規則套件算出的結果，依交易整組取代。 */
export const POSTINGS = table({
  name: "postings",
  columns: {
    tx_id: nonEmpty,
    payment_account_id: nullable(nonEmpty),
    subcategory_id: nullable(nonEmpty),
    amount: integer,
    orig_currency: nullable(nonEmpty),
    orig_amount: nullable(integer),
    fx_rate: nullable(real),
    is_estimate: boolean,
  },
  rowId: "id",
  write: { mode: "replaceByTransaction", key: "tx_id" },
  // 依寫入的順序。
  readAll: "ORDER BY t.id",
});

/** 稽核紀錄的一列：一個欄位的舊值和新值（JSON 字串），由 Go 規則套件產生。只新增。 */
export const AUDIT_LOG = table({
  name: "audit_log",
  columns: {
    tx_id: nonEmpty,
    field: nonEmpty,
    old_value: nullable(text),
    new_value: nullable(text),
    reason: nonEmpty,
    actor: nonEmpty,
    created_at: nonEmpty,
  },
  rowId: "id",
  write: { mode: "append" },
  readAll: "ORDER BY t.id",
});

/**
 * 送出寫入的全部資料表，依寫入的順序（外鍵）：主類別在子類別前、子類別在品項偏好和店家前，
 * 設定在交易前（同一次送出的交易和分錄可能用到新增的店家、付款帳戶或子類別），交易在分錄和稽核紀錄前。
 */
export const TABLES = [
  PAYMENT_ACCOUNTS,
  CATEGORIES,
  SUBCATEGORIES,
  TAGS,
  ITEM_PREFERENCES,
  MERCHANTS,
  TRANSACTIONS,
  POSTINGS,
  AUDIT_LOG,
] as const;

/**
 * 不由送出寫入的資料表：沒有描述，不在匯出中。
 * commits 是送出編號，只用來處理重送；ledger 是帳本版本號，由 commit.ts 的流程直接讀寫；
 * monthly_summary 是月彙總，Worker 在送出的 batch 從分錄加總（monthly-summary.ts，ADR-0010），可以從分錄重建。
 */
export const NOT_WRITTEN_BY_COMMIT = ["commits", "ledger", "monthly_summary"] as const;

type AnyTable = (typeof TABLES)[number];

/** 送出中一張資料表的一列。 */
export type CommitRowOf<T extends Table> = RowOf<T["columns"]>;
/** 讀取時一張資料表的一列：columns 加上 readOnly。 */
export type RecordOf<T extends Table> = RowOf<T["columns"]> & RowOf<T["readOnly"]>;

/** 送出的 rows：每張資料表的列。 */
export type CommitRows = { [T in AnyTable as T["name"]]: CommitRowOf<T>[] };

/** 這張資料表在 D1 的全部欄位：columns、readOnly 和列 id。 */
export const d1Columns = (t: Table) => [...Object.keys(t.columns), ...Object.keys(t.readOnly), ...(t.rowId ? [t.rowId] : [])];

/** 讀取的欄位清單：columns 加上 readOnly，去掉 omit。alias 是 SQL 中資料表的別名。 */
export function selectColumns(t: Table, { alias, omit = [] }: { alias?: string; omit?: readonly string[] } = {}) {
  return [...Object.keys(t.columns), ...Object.keys(t.readOnly)]
    .filter((c) => !omit.includes(c))
    .map((c) => (alias ? `${alias}.${c}` : c))
    .join(", ");
}

/** 讀全部列的語句，依描述的 readAll 排序。 */
export const selectAll = (db: D1Database, t: Table) => db.prepare(`SELECT ${selectColumns(t, { alias: "t" })} FROM ${t.name} t ${t.readAll}`);

/** 把讀到的列中要轉換的欄位（D1 的 0／1）轉成回應的型別。不在描述裡的欄位照原樣留著。 */
export function fromDb<T extends Table>(t: T, rows: Record<string, unknown>[]): RecordOf<T>[] {
  const columns = Object.entries({ ...t.columns, ...t.readOnly });
  return rows.map((r) => {
    const out: Record<string, unknown> = { ...r };
    for (const [name, c] of columns) if (name in r) out[name] = c.fromDb(r[name]);
    return out as RecordOf<T>;
  });
}

/** 一列寫進 D1 的值，依 columns 的順序。 */
const valuesOf = (t: Table, row: Record<string, unknown>) => Object.entries(t.columns).map(([name, c]) => c.toDb(row[name]));

/** D1 每個語句最多綁 100 個參數。 */
const MAX_PARAMS = 100;

/**
 * 多列 INSERT 的語句：`INSERT INTO 資料表 (欄位, …) VALUES (?, …), (?, …) tail`。
 * 每個語句最多 MAX_PARAMS 個參數，列多時拆成多個語句。呼叫的一方把它們放在同一個 batch：任何一列失敗時整批不寫入。
 */
export function insertStatements(db: D1Database, t: Table, rows: Record<string, unknown>[], tail = ""): D1PreparedStatement[] {
  if (rows.length === 0) return [];
  const names = Object.keys(t.columns);
  const perStatement = Math.floor(MAX_PARAMS / names.length);
  const placeholders = `(${names.map(() => "?").join(", ")})`;
  const statements: D1PreparedStatement[] = [];
  for (let i = 0; i < rows.length; i += perStatement) {
    const chunk = rows.slice(i, i + perStatement);
    const sql = `INSERT INTO ${t.name} (${names.join(", ")}) VALUES ${chunk.map(() => placeholders).join(", ")} ${tail}`;
    statements.push(db.prepare(sql).bind(...chunk.flatMap((row) => valuesOf(t, row))));
  }
  return statements;
}

/**
 * 依 key 覆寫一列的 UPDATE：columns（預設是 key 以外的全部欄位）換成送來的值，再加上 extraSet（例如版本加 1）。
 * 只用在 key 是單一欄位的資料表。
 */
export function updateStatement(
  db: D1Database,
  t: Table,
  key: string,
  row: Record<string, unknown>,
  { extraSet, columns }: { extraSet?: string; columns?: readonly string[] } = {},
): D1PreparedStatement {
  const others = (columns ?? Object.keys(t.columns)).filter((c) => c !== key);
  const set = [...others.map((c, i) => `${c} = ?${i + 2}`), ...(extraSet ? [extraSet] : [])].join(", ");
  const toDb = (c: string) => t.columns[c].toDb(row[c]);
  return db.prepare(`UPDATE ${t.name} SET ${set} WHERE ${key} = ?1`).bind(toDb(key), ...others.map(toDb));
}

/** 依描述的寫入方式寫入一張資料表的列。 */
export function writeStatements(db: D1Database, t: Table, rows: Record<string, unknown>[], groups: string[] = []): D1PreparedStatement[] {
  // 交易的 upsert 要比對版本、版本加 1，由 commit.ts 的流程用 insertStatements 和 updateStatement 寫入（見 TRANSACTIONS）。
  if (t.name === TRANSACTIONS.name) throw new Error("交易列不走一般的寫入方式");
  const w = t.write;
  switch (w.mode) {
    case "append":
      return insertStatements(db, t, rows);
    case "upsert": {
      const update = Object.keys(t.columns)
        .filter((c) => !w.key.includes(c))
        .map((c) => `${c} = excluded.${c}`)
        .join(", ");
      return insertStatements(db, t, rows, `ON CONFLICT (${w.conflict ?? w.key.join(", ")}) DO UPDATE SET ${update}`);
    }
    case "replaceByTransaction": {
      // 先刪掉這些交易的全部舊列。ids 以 JSON 陣列綁成 1 個參數，不受每個語句 100 個參數的限制。
      const txIds = [...new Set([...groups, ...rows.map((r) => r[w.key])])];
      if (txIds.length === 0) return [];
      return [
        db.prepare(`DELETE FROM ${t.name} WHERE ${w.key} IN (SELECT value FROM json_each(?1))`).bind(JSON.stringify(txIds)),
        ...insertStatements(db, t, rows),
      ];
    }
  }
}
