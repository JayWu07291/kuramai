import { defaultPayment, findPaymentAccount } from "./accounts";
import { type AuditSnapshot, auditChanges, auditRow } from "./audit";
import { ApiError, validationError } from "./errors";
import { allowedMethods, fitMethod, methodRule, PAYMENT_METHOD_LABELS, type PaymentMethod } from "./payment";
import { assertBalanced, expensePostings, incomePostings, type Posting } from "./postings";
import { addToMonthlySummary, removeFromMonthlySummary } from "./summary";
import { assertTagsExist, type Tag, tagsOfTransactions } from "./tags";

export type Kind = "expense" | "income";

/** 記帳的裝置：也是稽核紀錄的操作者。 */
export type Source = "mobile" | "web";

export type NewTransaction = {
  id: string;
  kind: Kind;
  date: string;
  item: string;
  note: string | null;
  categoryId: number;
  amount: number;
  /** 沒帶時用全域上次使用的付款帳戶。 */
  paymentAccountId: number | null;
  /** 只有支出有付款方式。沒帶時用預設值，或帳戶允許的第一個。 */
  paymentMethod: PaymentMethod | null;
  tagIds: number[];
  source: Source;
};

/** 使用者可以修改的欄位。 */
export type TransactionFields = Omit<NewTransaction, "id" | "source">;

/** 修改交易：version 是用戶端看到的版本；只帶要改的欄位。 */
export type TransactionPatch = Partial<TransactionFields> & { version: number; source: Source };

export type Transaction = {
  id: string;
  kind: Kind;
  date: string;
  item: string;
  note: string | null;
  /** 正的金額；支出或收入由 kind 區分。 */
  amount: number;
  category: { id: number; name: string; icon: string | null; color: string | null };
  paymentAccount: { id: number; name: string };
  /** 支出的付款方式；收入是 null。 */
  paymentMethod: PaymentMethod | null;
  tags: Tag[];
  status: "pending" | "cleared" | "reconciled" | "void";
  source: "mobile" | "web" | "statement";
  version: number;
  createdAt: string;
  updatedAt: string;
};

type Row = {
  id: string;
  kind: Kind;
  date: string;
  item: string;
  note: string | null;
  payment_method: PaymentMethod | null;
  status: Transaction["status"];
  source: Transaction["source"];
  version: number;
  created_at: string;
  updated_at: string;
  account_id: number;
  amount: number;
  account_type: "asset" | "income" | "expense" | "equity";
  account_name: string;
  account_icon: string | null;
  account_color: string | null;
};

/** 依條件讀出交易（含分錄和標籤），排序為交易日由新到舊、同一天依建立時間由新到舊。 */
async function queryTransactions(db: D1Database, where: string, ...binds: unknown[]): Promise<Transaction[]> {
  const { results } = await db
    .prepare(
      `SELECT t.id, t.kind, t.date, t.item, t.note, t.payment_method, t.status, t.source, t.version,
              t.created_at, t.updated_at,
              p.account_id, p.amount,
              a.type AS account_type, a.name AS account_name,
              a.icon AS account_icon, a.color AS account_color
       FROM transactions t
       JOIN postings p ON p.tx_id = t.id
       JOIN accounts a ON a.id = p.account_id
       WHERE t.deleted_at IS NULL AND ${where}
       ORDER BY t.date DESC, t.created_at DESC, t.id, p.id`,
    )
    .bind(...binds)
    .all<Row>();

  const byId = new Map<string, Row[]>();
  for (const row of results) {
    const rows = byId.get(row.id);
    if (rows) rows.push(row);
    else byId.set(row.id, [row]);
  }
  const tags = await tagsOfTransactions(db, [...byId.keys()]);
  return [...byId.values()].map((rows) => toTransaction(rows, tags.get(rows[0].id) ?? []));
}

function toTransaction(rows: Row[], tags: Tag[]): Transaction {
  const t = rows[0];
  // 小類的帳戶類型和交易種類相同：支出記在支出小類，收入記在收入小類。
  const category = rows.find((r) => r.account_type === t.kind);
  const account = rows.find((r) => r.account_type === "asset");
  if (!category || !account) throw new Error(`交易 ${t.id} 的分錄不完整`);
  return {
    id: t.id,
    kind: t.kind,
    date: t.date,
    item: t.item,
    note: t.note,
    // 收入記在收入小類上是負的。
    amount: Math.abs(category.amount),
    category: {
      id: category.account_id,
      name: category.account_name,
      icon: category.account_icon,
      color: category.account_color,
    },
    paymentAccount: { id: account.account_id, name: account.account_name },
    paymentMethod: t.payment_method,
    tags,
    status: t.status,
    source: t.source,
    version: t.version,
    createdAt: t.created_at,
    updatedAt: t.updated_at,
  };
}

/** 一筆沒有刪除的交易。 */
export async function getTransaction(db: D1Database, id: string): Promise<Transaction | null> {
  const [tx] = await queryTransactions(db, "t.id = ?", id);
  return tx ?? null;
}

const notFound = () => new ApiError(404, "NOT_FOUND", "找不到這筆交易，可能已經刪除");

/** 一筆沒有刪除的交易，找不到時回傳 404。 */
export async function requireTransaction(db: D1Database, id: string): Promise<Transaction> {
  const tx = await getTransaction(db, id);
  if (!tx) throw notFound();
  return tx;
}

/** 帶舊的 version 修改或刪除：409，附上伺服器目前的版本。 */
export class VersionConflict extends ApiError {
  constructor(readonly current: Transaction) {
    super(409, "VERSION_CONFLICT", "這筆交易已經在別的地方改過，請重新載入");
  }

  override toBody() {
    return { ...super.toBody(), current: this.current };
  }
}

/**
 * 修改和刪除的 batch 的第一個語句：version 不符或已刪除時讓整個 batch 失敗並回滾，
 * 擋住讀完版本到寫入之間被別的請求改掉的情況。SQLite 只能在 trigger 裡 RAISE，
 * 所以用 json() 解析 UUID 失敗來中止；參數取自那一列，SQLite 不會提前算。
 */
function guardVersion(db: D1Database, id: string, version: number): D1PreparedStatement {
  return db
    .prepare(
      `SELECT CASE WHEN version = ?2 AND deleted_at IS NULL THEN 1 ELSE json(id) END
       FROM transactions WHERE id = ?1`,
    )
    .bind(id, version);
}

const isGuardFailure = (err: unknown) => err instanceof Error && err.message.includes("malformed JSON");

/** 被 guardVersion 擋下時，改回報 404 或 409。 */
async function conflictOr(db: D1Database, id: string, err: unknown): Promise<unknown> {
  if (!isGuardFailure(err)) return err;
  const current = await getTransaction(db, id);
  return current ? new VersionConflict(current) : notFound();
}

async function storedPostings(db: D1Database, id: string): Promise<Posting[]> {
  const { results } = await db
    .prepare("SELECT account_id AS accountId, amount FROM postings WHERE tx_id = ?")
    .bind(id)
    .all<Posting>();
  return results;
}

/** 稽核紀錄比對的欄位。標籤依 id 排序，換順序不算修改。 */
function snapshot(fields: AuditSnapshot): AuditSnapshot {
  return { ...fields, tagIds: [...fields.tagIds].sort((a, b) => a - b) };
}

const snapshotOf = (tx: Transaction) =>
  snapshot({
    kind: tx.kind,
    date: tx.date,
    item: tx.item,
    note: tx.note,
    categoryId: tx.category.id,
    amount: tx.amount,
    paymentAccountId: tx.paymentAccount.id,
    paymentMethod: tx.paymentMethod,
    tagIds: tx.tags.map((t) => t.id),
  });

const newPostings = (kind: Kind, categoryId: number, accountId: number, amount: number) =>
  (kind === "income" ? incomePostings : expensePostings)(categoryId, accountId, amount);

const insertPostings = (db: D1Database, id: string, postings: Posting[]) =>
  postings.map((p) =>
    db.prepare("INSERT INTO postings (tx_id, account_id, amount) VALUES (?, ?, ?)").bind(id, p.accountId, p.amount),
  );

const insertTags = (db: D1Database, id: string, tagIds: number[]) =>
  tagIds.map((tagId) => db.prepare("INSERT INTO transaction_tags (tx_id, tag_id) VALUES (?, ?)").bind(id, tagId));

async function assertCategory(db: D1Database, kind: Kind, id: number): Promise<void> {
  const row = await db
    .prepare(
      `SELECT 1 FROM accounts
       WHERE id = ? AND type = ? AND is_group = 0 AND archived_at IS NULL`,
    )
    .bind(id, kind)
    .first();
  if (!row) {
    const message = kind === "income" ? "收入必須記在一個收入小類上" : "支出必須記在一個支出小類上";
    throw new ApiError(400, "INVALID_CATEGORY", message);
  }
}

/**
 * 決定交易記在哪個付款帳戶、用什麼付款方式，並檢查兩者的組合。
 * 沒帶付款方式時用 keep（修改時是原本的付款方式），不合帳戶的規則時改用帳戶允許的第一個。
 */
async function resolvePayment(
  db: D1Database,
  input: Pick<NewTransaction, "kind" | "paymentAccountId" | "paymentMethod">,
  keep: PaymentMethod | null = null,
): Promise<{ accountId: number; method: PaymentMethod | null }> {
  let account: { id: number; isCash: boolean } | null;
  let fallback: PaymentMethod | null = keep;
  if (input.paymentAccountId === null) {
    const d = await defaultPayment(db, input.kind);
    account = { id: d.accountId, isCash: d.isCash };
    fallback = d.method;
  } else {
    account = await findPaymentAccount(db, input.paymentAccountId);
    if (!account) throw new ApiError(400, "INVALID_PAYMENT_ACCOUNT", "必須選擇一個沒有封存的付款帳戶");
  }
  if (input.kind === "income") return { accountId: account.id, method: null };

  const method = input.paymentMethod ?? fitMethod(account.isCash, fallback);
  if (!allowedMethods(account.isCash).includes(method)) {
    throw new ApiError(400, "INVALID_PAYMENT_METHOD", `${methodRule(account.isCash)}，不能用${PAYMENT_METHOD_LABELS[method]}`);
  }
  return { accountId: account.id, method };
}

const isDuplicateId = (err: unknown) =>
  err instanceof Error && err.message.includes("UNIQUE constraint failed: transactions.id");

/**
 * 新增一筆交易。id 是用戶端產生的冪等鍵：同一個 id 重送時，
 * 回傳已存在的那一筆（created = false），不會新增第二筆。
 */
export async function createTransaction(
  db: D1Database,
  input: NewTransaction,
): Promise<{ transaction: Transaction; created: boolean }> {
  const existing = await getTransaction(db, input.id);
  if (existing) return { transaction: existing, created: false };

  await assertCategory(db, input.kind, input.categoryId);
  await assertTagsExist(db, input.tagIds);
  const { accountId, method } = await resolvePayment(db, input);
  const postings = newPostings(input.kind, input.categoryId, accountId, input.amount);
  assertBalanced(postings);
  const now = new Date().toISOString();
  const { id: _id, source: _source, ...fields } = input;
  const after = snapshot({ ...fields, paymentAccountId: accountId, paymentMethod: method });

  try {
    await db.batch([
      db
        .prepare(
          `INSERT INTO transactions (id, kind, date, item, note, payment_method, source, created_at, updated_at)
           VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
        )
        .bind(input.id, input.kind, input.date, input.item, input.note, method, input.source, now, now),
      ...insertPostings(db, input.id, postings),
      ...insertTags(db, input.id, input.tagIds),
      ...addToMonthlySummary(db, input.date, postings),
      ...auditChanges(db, input.id, null, after, "新增", input.source, now),
    ]);
  } catch (err) {
    // 兩個重送同時抵達時，後到的那個撞上主鍵，改回傳先寫入的那一筆。
    const raced = isDuplicateId(err) ? await getTransaction(db, input.id) : null;
    if (raced) return { transaction: raced, created: false };
    throw err;
  }

  const transaction = await getTransaction(db, input.id);
  if (!transaction) throw new Error(`剛寫入的交易 ${input.id} 讀不到`);
  return { transaction, created: true };
}

/**
 * 修改交易：沒帶的欄位維持原本的值，分錄和標籤整組換掉。月份彙總先扣掉原本的分錄（原本交易日的月份），
 * 再加上新的分錄（新交易日的月份），所以改交易日跨月、改金額、改小類都正確。
 */
export async function updateTransaction(db: D1Database, id: string, patch: TransactionPatch): Promise<Transaction> {
  const current = await requireTransaction(db, id);
  if (current.version !== patch.version) throw new VersionConflict(current);

  const kind = patch.kind ?? current.kind;
  if (kind === "income" && patch.paymentMethod != null) throw validationError("收入沒有付款方式");
  const categoryId = patch.categoryId ?? current.category.id;
  const tagIds = patch.tagIds ?? current.tags.map((t) => t.id);
  await assertCategory(db, kind, categoryId);
  await assertTagsExist(db, tagIds);
  const { accountId, method } = await resolvePayment(
    db,
    { kind, paymentAccountId: patch.paymentAccountId ?? current.paymentAccount.id, paymentMethod: patch.paymentMethod ?? null },
    current.paymentMethod,
  );
  const next = snapshot({
    kind,
    date: patch.date ?? current.date,
    item: patch.item ?? current.item,
    note: patch.note !== undefined ? patch.note : current.note,
    categoryId,
    amount: patch.amount ?? current.amount,
    paymentAccountId: accountId,
    paymentMethod: method,
    tagIds,
  });
  const postings = newPostings(kind, categoryId, accountId, next.amount);
  assertBalanced(postings);
  const before = await storedPostings(db, id);
  const now = new Date().toISOString();

  try {
    await db.batch([
      guardVersion(db, id, patch.version),
      db
        .prepare(
          `UPDATE transactions
           SET kind = ?, date = ?, item = ?, note = ?, payment_method = ?, version = version + 1, updated_at = ?
           WHERE id = ? AND version = ?`,
        )
        .bind(kind, next.date, next.item, next.note, method, now, id, patch.version),
      db.prepare("DELETE FROM postings WHERE tx_id = ?").bind(id),
      ...insertPostings(db, id, postings),
      db.prepare("DELETE FROM transaction_tags WHERE tx_id = ?").bind(id),
      ...insertTags(db, id, tagIds),
      ...removeFromMonthlySummary(db, current.date, before),
      ...addToMonthlySummary(db, next.date, postings),
      ...auditChanges(db, id, snapshotOf(current), next, "修改", patch.source, now),
    ]);
  } catch (err) {
    throw await conflictOr(db, id, err);
  }
  return requireTransaction(db, id);
}

/** 軟刪除：交易和分錄留著，月份彙總扣掉它的分錄。回傳刪除後的版本。 */
export async function deleteTransaction(
  db: D1Database,
  id: string,
  { version, source }: { version: number; source: Source },
): Promise<Transaction> {
  const current = await requireTransaction(db, id);
  if (current.version !== version) throw new VersionConflict(current);
  const before = await storedPostings(db, id);
  const now = new Date().toISOString();

  try {
    await db.batch([
      guardVersion(db, id, version),
      db
        .prepare("UPDATE transactions SET deleted_at = ?1, version = version + 1, updated_at = ?1 WHERE id = ?2 AND version = ?3")
        .bind(now, id, version),
      ...removeFromMonthlySummary(db, current.date, before),
      auditRow(db, id, "deletedAt", null, JSON.stringify(now), "刪除", source, now),
    ]);
  } catch (err) {
    throw await conflictOr(db, id, err);
  }
  return { ...current, version: version + 1, updatedAt: now };
}

/** 某個月（YYYY-MM）依交易日歸屬的交易。 */
export async function listTransactionsOfMonth(db: D1Database, month: string): Promise<Transaction[]> {
  const [year, m] = month.split("-").map(Number);
  const next = m === 12 ? `${year + 1}-01` : `${year}-${String(m + 1).padStart(2, "0")}`;
  return queryTransactions(db, "t.date >= ? AND t.date < ?", `${month}-01`, `${next}-01`);
}
