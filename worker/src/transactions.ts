import { defaultPayment, findPaymentAccount } from "./accounts";
import { ApiError } from "./errors";
import { allowedMethods, fitMethod, methodRule, PAYMENT_METHOD_LABELS, type PaymentMethod } from "./payment";
import { assertBalanced, expensePostings, incomePostings } from "./postings";
import { addToMonthlySummary } from "./summary";
import { assertTagsExist, type Tag, tagsOfTransactions } from "./tags";

export type Kind = "expense" | "income";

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
  source: "mobile" | "web";
};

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

async function getTransaction(db: D1Database, id: string): Promise<Transaction | null> {
  const [tx] = await queryTransactions(db, "t.id = ?", id);
  return tx ?? null;
}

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

/** 決定交易記在哪個付款帳戶、用什麼付款方式，並檢查兩者的組合。 */
async function resolvePayment(
  db: D1Database,
  input: NewTransaction,
): Promise<{ accountId: number; method: PaymentMethod | null }> {
  let account: { id: number; isCash: boolean } | null;
  let fallback: PaymentMethod | null = null;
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
  const toPostings = input.kind === "income" ? incomePostings : expensePostings;
  const postings = toPostings(input.categoryId, accountId, input.amount);
  assertBalanced(postings);
  const now = new Date().toISOString();

  try {
    await db.batch([
      db
        .prepare(
          `INSERT INTO transactions (id, kind, date, item, note, payment_method, source, created_at, updated_at)
           VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
        )
        .bind(input.id, input.kind, input.date, input.item, input.note, method, input.source, now, now),
      ...postings.map((p) =>
        db
          .prepare("INSERT INTO postings (tx_id, account_id, amount) VALUES (?, ?, ?)")
          .bind(input.id, p.accountId, p.amount),
      ),
      ...input.tagIds.map((tagId) =>
        db.prepare("INSERT INTO transaction_tags (tx_id, tag_id) VALUES (?, ?)").bind(input.id, tagId),
      ),
      ...addToMonthlySummary(db, input.date, postings),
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

/** 某個月（YYYY-MM）依交易日歸屬的交易。 */
export async function listTransactionsOfMonth(db: D1Database, month: string): Promise<Transaction[]> {
  const [year, m] = month.split("-").map(Number);
  const next = m === 12 ? `${year + 1}-01` : `${year}-${String(m + 1).padStart(2, "0")}`;
  return queryTransactions(db, "t.date >= ? AND t.date < ?", `${month}-01`, `${next}-01`);
}
