export type Check = (value: unknown) => boolean;

export const MONTH = /^\d{4}-(0[1-9]|1[0-2])$/;

const isString: Check = (v) => typeof v === "string";
export const isNonEmpty: Check = (v) => typeof v === "string" && v.length > 0;
export const isInteger: Check = (v) => Number.isSafeInteger(v);
const isBoolean: Check = (v) => typeof v === "boolean";
const isDate: Check = (v) => typeof v === "string" && /^\d{4}-\d{2}-\d{2}$/.test(v);

export type Column<T> = { check: Check; toDb: (value: T) => unknown; fromDb: (value: unknown) => T };

const column = <T>(check: Check): Column<T> => ({ check, toDb: (v) => v, fromDb: (v) => v as T });

const text = column<string>(isString);
const nonEmpty = column<string>(isNonEmpty);
const date = column<string>(isDate);
const integer = column<number>(isInteger);
const rate = column<number>((v) => typeof v === "number" && Number.isFinite(v) && v >= 0);
const boolean: Column<boolean> = { check: isBoolean, toDb: (b) => (b ? 1 : 0), fromDb: (v) => v === 1 };

type JsonObject = Record<string, unknown>;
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

type Columns = Record<string, Column<any>>;

export type RowOf<C extends Columns> = { [K in keyof C]: C[K] extends Column<infer T> ? T : never };

type Write<K extends string = string> =
  | { mode: "append" }
  | { mode: "upsert"; key: readonly K[]; conflict?: string }
  | { mode: "replaceByTransaction"; key: K };

export type Table<N extends string = string, C extends Columns = Columns, R extends Columns = Columns> = {
  name: N;
  columns: C;
  readOnly: R;
  rowId?: string;
  write: Write;
  cascade?: readonly string[];
  readAll: string;
};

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
  readAll: "JOIN categories c ON c.id = t.category_id ORDER BY c.kind, c.sort_order, c.id, t.sort_order, t.id",
});

export const TAGS = table({
  name: "tags",
  columns: { id: nonEmpty, name: nonEmpty, sort_order: integer },
  write: { mode: "upsert", key: ["id"] },
  readAll: "ORDER BY t.sort_order, t.id",
});

export const ITEM_PREFERENCES = table({
  name: "item_preferences",
  columns: { subcategory_id: nonEmpty, item: nonEmpty, hidden: boolean, updated_at: nonEmpty },
  write: { mode: "upsert", key: ["subcategory_id", "item"] },
  readAll: "ORDER BY t.subcategory_id, t.item",
});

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
  readAll: "ORDER BY t.name, t.id",
});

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
    actual_amount: nullable(integer),
    input: jsonObject,
    pending_fill: boolean,
  },
  cascade: ["input", "pending_fill"],
  readOnly: { version: integer },
  write: { mode: "upsert", key: ["id"] },
  readAll: "ORDER BY t.date DESC, t.created_at DESC, t.id",
});

export const POSTINGS = table({
  name: "postings",
  columns: {
    tx_id: nonEmpty,
    payment_account_id: nullable(nonEmpty),
    subcategory_id: nullable(nonEmpty),
    amount: integer,
    orig_currency: nullable(nonEmpty),
    orig_amount: nullable(integer),
    fx_rate: nullable(rate),
    is_estimate: boolean,
  },
  rowId: "id",
  write: { mode: "replaceByTransaction", key: "tx_id" },
  readAll: "ORDER BY t.id",
});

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

export const NOT_WRITTEN_BY_COMMIT = ["commits", "ledger", "monthly_summary"] as const;

type AnyTable = (typeof TABLES)[number];

export type CommitRowOf<T extends Table> = RowOf<T["columns"]>;
export type RecordOf<T extends Table> = RowOf<T["columns"]> & RowOf<T["readOnly"]>;

export type CommitRows = { [T in AnyTable as T["name"]]: CommitRowOf<T>[] };

export const d1Columns = (t: Table) => [...Object.keys(t.columns), ...Object.keys(t.readOnly), ...(t.rowId ? [t.rowId] : [])];

export function selectColumns(t: Table, { alias, omit = [] }: { alias?: string; omit?: readonly string[] } = {}) {
  return [...Object.keys(t.columns), ...Object.keys(t.readOnly)]
    .filter((c) => !omit.includes(c))
    .map((c) => (alias ? `${alias}.${c}` : c))
    .join(", ");
}

export const selectAll = (db: D1Database, t: Table) => db.prepare(`SELECT ${selectColumns(t, { alias: "t" })} FROM ${t.name} t ${t.readAll}`);

export function fromDb<T extends Table>(t: T, rows: Record<string, unknown>[]): RecordOf<T>[] {
  const columns = Object.entries({ ...t.columns, ...t.readOnly });
  return rows.map((r) => {
    const out: Record<string, unknown> = { ...r };
    for (const [name, c] of columns) if (name in r) out[name] = c.fromDb(r[name]);
    return out as RecordOf<T>;
  });
}

const valuesOf = (t: Table, row: Record<string, unknown>) => Object.entries(t.columns).map(([name, c]) => c.toDb(row[name]));

const MAX_PARAMS = 100;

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

export function writeStatements(db: D1Database, t: Table, rows: Record<string, unknown>[], txIds: string[] = []): D1PreparedStatement[] {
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
      const ids = [...new Set([...txIds, ...rows.map((r) => r[w.key])])];
      if (ids.length === 0) return [];
      return [
        db.prepare(`DELETE FROM ${t.name} WHERE ${w.key} IN (SELECT value FROM json_each(?1))`).bind(JSON.stringify(ids)),
        ...insertStatements(db, t, rows),
      ];
    }
  }
}
