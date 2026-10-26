import { ApiError } from "./errors";
import type { PaymentMethod } from "./payment";
import { decode, type ExchangeSide, type ForeignAmount, type PostingRow, rolesOf, storedPosting } from "./postings";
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
  /** 正的台幣金額；支出或收入由 kind 區分。外幣交易還沒抓到匯率時是 null。 */
  amount: number | null;
  /** 台幣金額是依市場匯率估算的。 */
  isEstimate: boolean;
  /** 外幣交易的原幣金額；台幣交易是 null。 */
  foreign: ForeignAmount | null;
  category: { id: number; name: string; icon: string | null; color: string | null };
  paymentAccount: AccountRef;
  /** 支出的付款方式；收入是 null。 */
  paymentMethod: PaymentMethod | null;
  /** 從台幣銀行帳戶用電子支付付外幣時實際扣的台幣金額（和 amount 相同）；其他交易是 null。 */
  homeAmount: number | null;
};

export type TransferTransaction = TransactionBase & {
  kind: "transfer";
  /** 正的台幣金額；兌換時是台幣那一邊的金額。 */
  amount: number;
  fromAccount: AccountRef;
  toAccount: AccountRef;
  /** 兌換付出和換到的金額，rate 是 1 單位外幣換了多少台幣；同幣別的轉帳是 null。 */
  exchange: { from: ExchangeSide; to: ExchangeSide; rate: number } | null;
  /**
   * 同幣別外幣帳戶之間的轉帳：轉過去的原幣金額，rate 是換算台幣用的換匯成本（市場匯率還沒抓到時是 null）。
   * 台幣帳戶之間的轉帳和兌換是 null。
   */
  foreign: ForeignAmount | null;
  /**
   * 外幣換回台幣時記在「匯兌損益」的台幣金額（GLOSSARY「匯兌損益」）：換少了是正的，換多了是負的，計入月支出。
   * category 是那個系統小類，首頁照支出畫出這一列。從分錄讀，換匯成本重算後跟著變。
   * 其他轉帳是 null；外幣那邊的換匯成本還沒算出來時也是 null。
   */
  fxGainLoss: { amount: number; category: CategorizedTransaction["category"] } | null;
};

/** 現金盤點（GLOSSARY「現金盤點」）：現金帳戶 −差額、「未記錄的現金支出」+差額。 */
export type CashCountTransaction = TransactionBase & {
  kind: typeof CASH_COUNT_KIND;
  /** 記成「未記錄的現金支出」的台幣金額，錢包比帳上多時是負的；外幣現金還沒抓到匯率時是 null。 */
  amount: number | null;
  isEstimate: boolean;
  /** 外幣現金帳戶的差額，原幣金額和 amount 同號；台幣現金帳戶是 null。 */
  foreign: ForeignAmount | null;
  category: CategorizedTransaction["category"];
  /** 盤點的現金帳戶。 */
  account: AccountRef;
  /** 盤點時輸入的錢包實際金額，幣別是帳戶的幣別。 */
  actualAmount: number;
};

/** 使用者記的交易：可以用 PATCH 修改的那些。 */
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

/**
 * 依條件讀出交易（含分錄和標籤），排序為交易日由新到舊、同一天依建立時間由新到舊。
 * 期初餘額不是支出、收入或轉帳，不列出，也不能從交易的 API 修改或刪除。
 */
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

/** 交易的分錄先由 codec 解碼成交易欄位，再補上名稱、圖示和標籤。 */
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
  const postings = rows.map(storedPosting);
  const fields = decode(
    { kind: t.kind, paymentMethod: t.payment_method, actualAmount: t.actual_amount },
    { postings, roles: rolesOf(t.kind, postings) },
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

/** 一筆沒有刪除的交易。 */
export async function getTransaction(db: D1Database, id: string): Promise<Transaction | null> {
  const [tx] = await queryTransactions(db, "t.id = ?", id);
  return tx ?? null;
}

export const notFound = () => new ApiError(404, "NOT_FOUND", "找不到這筆交易，可能已經刪除");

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

/** 某個月（YYYY-MM）依交易日歸屬的交易。 */
export async function listTransactionsOfMonth(db: D1Database, month: string): Promise<Transaction[]> {
  const [year, m] = month.split("-").map(Number);
  const next = m === 12 ? `${year + 1}-01` : `${year}-${String(m + 1).padStart(2, "0")}`;
  return queryTransactions(db, "t.date >= ? AND t.date < ?", `${month}-01`, `${next}-01`);
}
