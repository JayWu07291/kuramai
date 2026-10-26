import { type Currency, HOME_CURRENCY } from "./currency";
import { ApiError } from "./errors";
import type { PaymentMethod } from "./payment";
import { type Tag, tagsOfTransactions } from "./tags";
import { CASH_COUNT_KIND, type CategoryKind, OPENING_BALANCE_KIND } from "./transaction-kinds";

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

/**
 * 外幣交易的原幣金額和匯率；匯率是 null 表示還沒抓到，估算金額還沒算出來。
 * 從外幣帳戶付、不是估算的交易，rate 是換匯成本。
 */
export type ForeignAmount = { currency: Currency; amount: number; rate: number | null };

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

/** 兌換一邊的金額，幣別是那個帳戶的幣別。 */
export type ExchangeSide = { currency: Currency; amount: number };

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

type Row = {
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
  account_id: number;
  amount: number;
  orig_currency: Currency | null;
  orig_amount: number | null;
  fx_rate: number | null;
  is_estimate: number;
  account_type: "asset" | "income" | "expense" | "equity";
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
              a.type AS account_type, a.name AS account_name,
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
  if (t.kind === "transfer") {
    // 外幣那一邊的台幣金額還沒算出來時是 0，所以依原幣金額分辨轉出和轉入。
    const sign = (r: Row) => r.orig_amount ?? r.amount;
    const to = rows.find((r) => r.account_type === "asset" && sign(r) > 0);
    const from = rows.find((r) => r.account_type === "asset" && sign(r) < 0);
    if (!to || !from) throw new Error(`轉帳 ${t.id} 的分錄不完整`);
    if (from.orig_currency !== null && to.orig_currency !== null) {
      return {
        ...base,
        kind: "transfer",
        amount: Math.abs(to.amount),
        fromAccount: { id: from.account_id, name: from.account_name },
        toAccount: { id: to.account_id, name: to.account_name },
        exchange: null,
        foreign: { currency: to.orig_currency, amount: Math.abs(to.orig_amount ?? 0), rate: to.fx_rate },
        fxGainLoss: null,
      };
    }
    // 換回台幣的兌換才有第三個分錄（匯兌損益），外幣那邊的換匯成本算出來之前，它的金額還不是真的。
    const gainLoss = rows.find((r) => r.account_type === "expense");
    const foreignSide = from.orig_currency !== null ? from : to.orig_currency !== null ? to : null;
    const home = foreignSide === from ? to : from;
    const side = (r: Row): ExchangeSide => ({
      currency: r.orig_currency ?? HOME_CURRENCY,
      amount: Math.abs(r.orig_amount ?? r.amount),
    });
    return {
      ...base,
      kind: "transfer",
      amount: Math.abs(home.amount),
      fromAccount: { id: from.account_id, name: from.account_name },
      toAccount: { id: to.account_id, name: to.account_name },
      exchange: foreignSide && {
        from: side(from),
        to: side(to),
        rate: Math.abs(home.amount) / Math.abs(foreignSide.orig_amount ?? 1),
      },
      foreign: null,
      fxGainLoss:
        gainLoss && from.fx_rate !== null
          ? {
              amount: gainLoss.amount,
              category: { id: gainLoss.account_id, name: gainLoss.account_name, icon: gainLoss.account_icon, color: gainLoss.account_color },
            }
          : null,
    };
  }
  // 小類的帳戶類型和交易種類相同：支出記在支出小類，收入記在收入小類；現金盤點記在支出的系統小類。
  const category = rows.find((r) => r.account_type === (t.kind === CASH_COUNT_KIND ? "expense" : t.kind));
  const account = rows.find((r) => r.account_type === "asset");
  if (!category || !account) throw new Error(`交易 ${t.id} 的分錄不完整`);
  const categoryRef = {
    id: category.account_id,
    name: category.account_name,
    icon: category.account_icon,
    color: category.account_color,
  };
  if (t.kind === CASH_COUNT_KIND) {
    const foreign: ForeignAmount | null =
      category.orig_currency !== null && category.orig_amount !== null
        ? { currency: category.orig_currency, amount: category.orig_amount, rate: category.fx_rate }
        : null;
    return {
      ...base,
      kind: t.kind,
      // 差額有正有負，不取絕對值。
      amount: foreign && foreign.rate === null ? null : category.amount,
      isEstimate: category.is_estimate === 1,
      foreign,
      category: categoryRef,
      account: { id: account.account_id, name: account.account_name },
      actualAmount: t.actual_amount ?? 0,
    };
  }
  const foreign: ForeignAmount | null =
    category.orig_currency !== null && category.orig_amount !== null
      ? { currency: category.orig_currency, amount: Math.abs(category.orig_amount), rate: category.fx_rate }
      : null;
  // 電子支付照實記的外幣付款只有小類那邊記原幣，台幣帳戶那邊是實際扣的台幣（paidPostings）；
  // 估算的兩邊都記原幣，從外幣帳戶付的帳戶那邊也記原幣。
  const actualHome = t.payment_method === "epay" && foreign !== null && account.orig_currency === null;
  return {
    ...base,
    kind: t.kind,
    // 收入記在收入小類上是負的。
    amount: foreign && foreign.rate === null ? null : Math.abs(category.amount),
    isEstimate: category.is_estimate === 1,
    foreign,
    category: categoryRef,
    paymentAccount: { id: account.account_id, name: account.account_name },
    paymentMethod: t.payment_method,
    homeAmount: actualHome ? Math.abs(account.amount) : null,
  };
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
