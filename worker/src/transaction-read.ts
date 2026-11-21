import { ApiError } from "./errors";
import type { PaymentMethod } from "./payment";
import { decode, type ExchangeSide, type ForeignAmount, type PostingRow, storedEntry } from "./postings";
import { type Tag, tagsOfTransactions } from "./tags";
import { CASH_COUNT_KIND, type CategoryKind, OPENING_BALANCE_KIND } from "./transaction-kinds";

export type { ExchangeSide, ForeignAmount } from "./postings";

type AccountRef = { id: number; name: string };

type TransactionBase = {
  id: string;
  date: string;
  item: string;
  note: string | null;
  tags: Tag[];
  status: "pending" | "cleared" | "reconciled" | "void";
  source: "mobile" | "web" | "statement";
  version: number;
  createdAt: string;
  updatedAt: string;
};

export type CategorizedTransaction = TransactionBase & {
  kind: CategoryKind;
  amount: number | null;
  isEstimate: boolean;
  foreign: ForeignAmount | null;
  category: { id: number; name: string; icon: string | null; color: string | null };
  paymentAccount: AccountRef;
  paymentMethod: PaymentMethod | null;
  homeAmount: number | null;
};

export type TransferTransaction = TransactionBase & {
  kind: "transfer";
  amount: number;
  fromAccount: AccountRef;
  toAccount: AccountRef;
  exchange: { from: ExchangeSide; to: ExchangeSide; rate: number } | null;
  foreign: ForeignAmount | null;
  fxGainLoss: { amount: number; category: CategorizedTransaction["category"] } | null;
};

export type CashCountTransaction = TransactionBase & {
  kind: typeof CASH_COUNT_KIND;
  amount: number | null;
  isEstimate: boolean;
  foreign: ForeignAmount | null;
  category: CategorizedTransaction["category"];
  account: AccountRef;
  actualAmount: number;
};

export type EntryTransaction = CategorizedTransaction | TransferTransaction;

export type Transaction = EntryTransaction | CashCountTransaction;

type Row = PostingRow & {
  id: string;
  kind: Transaction["kind"];
  date: string;
  item: string;
  note: string | null;
  payment_method: PaymentMethod | null;
  status: Transaction["status"];
  source: Transaction["source"];
  version: number;
  created_at: string;
  updated_at: string;
  actual_amount: number | null;
  account_name: string;
  account_icon: string | null;
  account_color: string | null;
};

async function queryTransactions(db: D1Database, where: string, ...binds: unknown[]): Promise<Transaction[]> {
  const { results } = await db
    .prepare(
      `SELECT t.id, t.kind, t.date, t.item, t.note, t.payment_method, t.status, t.source, t.version,
              t.created_at, t.updated_at, t.actual_amount,
              p.account_id, p.amount, p.orig_currency, p.orig_amount, p.fx_rate, p.is_estimate,
              a.type AS account_type, a.currency AS account_currency, a.name AS account_name,
              a.icon AS account_icon, a.color AS account_color
       FROM transactions t
       JOIN postings p ON p.tx_id = t.id
       JOIN accounts a ON a.id = p.account_id
       WHERE t.deleted_at IS NULL AND t.kind != '${OPENING_BALANCE_KIND}' AND ${where}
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
  const base = {
    id: t.id,
    date: t.date,
    item: t.item,
    note: t.note,
    tags,
    status: t.status,
    source: t.source,
    version: t.version,
    createdAt: t.created_at,
    updatedAt: t.updated_at,
  };
  const fields = decode(
    { kind: t.kind, paymentMethod: t.payment_method, actualAmount: t.actual_amount },
    storedEntry(t.kind, rows),
  );
  const rowOf = (id: number) => {
    const row = rows.find((r) => r.account_id === id);
    if (!row) throw new Error(`交易 ${t.id} 沒有帳戶 ${id} 的分錄`);
    return row;
  };
  const account = (id: number): AccountRef => ({ id, name: rowOf(id).account_name });
  const category = (id: number): CategorizedTransaction["category"] => {
    const row = rowOf(id);
    return { id, name: row.account_name, icon: row.account_icon, color: row.account_color };
  };
  switch (fields.kind) {
    case "transfer":
      return {
        ...base,
        kind: fields.kind,
        amount: fields.home,
        fromAccount: account(fields.fromAccountId),
        toAccount: account(fields.toAccountId),
        exchange: fields.exchange,
        foreign: fields.foreign,
        fxGainLoss: fields.fxGainLoss && { amount: fields.fxGainLoss.amount, category: category(fields.fxGainLoss.categoryId) },
      };
    case CASH_COUNT_KIND:
      return {
        ...base,
        kind: fields.kind,
        amount: fields.home,
        isEstimate: fields.isEstimate,
        foreign: fields.foreign,
        category: category(fields.categoryId),
        account: account(fields.accountId),
        actualAmount: fields.actualAmount,
      };
    case OPENING_BALANCE_KIND:
      throw new Error(`期初餘額 ${t.id} 不在交易列表上`);
    default:
      return {
        ...base,
        kind: fields.kind,
        amount: fields.home,
        isEstimate: fields.isEstimate,
        foreign: fields.foreign,
        category: category(fields.categoryId),
        paymentAccount: account(fields.paymentAccountId),
        paymentMethod: fields.paymentMethod,
        homeAmount: fields.homeAmount,
      };
  }
}

export async function getTransaction(db: D1Database, id: string): Promise<Transaction | null> {
  const [tx] = await queryTransactions(db, "t.id = ?", id);
  return tx ?? null;
}

export const notFound = () => new ApiError(404, "NOT_FOUND", "找不到這筆交易，可能已經刪除");

export async function requireTransaction(db: D1Database, id: string): Promise<Transaction> {
  const tx = await getTransaction(db, id);
  if (!tx) throw notFound();
  return tx;
}

export class VersionConflict extends ApiError {
  constructor(readonly current: Transaction) {
    super(409, "VERSION_CONFLICT", "這筆交易已經在別的地方改過，請重新載入");
  }

  override toBody() {
    return { ...super.toBody(), current: this.current };
  }
}

export async function listTransactionsOfMonth(db: D1Database, month: string): Promise<Transaction[]> {
  const [year, m] = month.split("-").map(Number);
  const next = m === 12 ? `${year + 1}-01` : `${year}-${String(m + 1).padStart(2, "0")}`;
  return queryTransactions(db, "t.date >= ? AND t.date < ?", `${month}-01`, `${next}-01`);
}
