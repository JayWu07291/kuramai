import type { PaymentAccount } from "./accounts";
import { auditChanges } from "./audit";
import { ApiError } from "./errors";
import { assertBalanced, type Posting } from "./postings";
import { OPENING_BALANCE_KIND, type Source } from "./transactions";

/** 帳戶頁的一列：付款帳戶和它的餘額。 */
export type AccountBalance = PaymentAccount & {
  archived: boolean;
  /** 期初餘額加上切換日當天和之後的分錄；沒設期初餘額時是所有分錄的加總。 */
  balance: number;
  /** 期初餘額和切換日（期初餘額交易的交易日）。 */
  openingBalance: { amount: number; date: string } | null;
};

/** 新增的付款帳戶都是台幣；外幣帳戶要記原幣餘額和換匯成本，在外幣現金的 ticket 做。 */
export type NewPaymentAccount = { name: string; isCash: boolean };

export type PaymentAccountPatch = { name?: string; archived?: boolean };

export type OpeningBalanceInput = { amount: number; date: string; source: Source };

type BalanceRow = {
  id: number;
  name: string;
  icon: string | null;
  currency: string;
  is_cash: number;
  archived_at: string | null;
  balance: number;
  opening_amount: number | null;
  opening_date: string | null;
};

/** 每個付款帳戶的期初餘額交易：期初餘額記在付款帳戶那一邊的分錄上。 */
const OPENING = `
  SELECT t.date, p.account_id, p.amount
  FROM transactions t
  JOIN postings p ON p.tx_id = t.id
  JOIN accounts a ON a.id = p.account_id AND a.type = 'asset'
  WHERE t.kind = '${OPENING_BALANCE_KIND}' AND t.deleted_at IS NULL`;

/** until 是 YYYY-MM-DD 時，餘額只算到那天為止（現金盤點的帳上餘額）；null 時算全部。 */
async function queryBalances(
  db: D1Database,
  until: string | null,
  where: string,
  ...binds: unknown[]
): Promise<AccountBalance[]> {
  const { results } = await db
    .prepare(
      `WITH opening AS (${OPENING})
       SELECT a.id, a.name, a.icon, a.currency, a.is_cash, a.archived_at,
              o.amount AS opening_amount, o.date AS opening_date,
              COALESCE((
                SELECT SUM(p.amount) FROM postings p
                JOIN transactions t ON t.id = p.tx_id
                WHERE p.account_id = a.id AND t.deleted_at IS NULL AND (o.date IS NULL OR t.date >= o.date)
                  AND (?1 IS NULL OR t.date <= ?1)
              ), 0) AS balance
       FROM accounts a
       LEFT JOIN opening o ON o.account_id = a.id
       WHERE a.type = 'asset' AND ${where}
       ORDER BY a.archived_at IS NOT NULL, a.sort_order, a.id`,
    )
    .bind(until, ...binds)
    .all<BalanceRow>();
  return results.map((r) => ({
    id: r.id,
    name: r.name,
    icon: r.icon,
    currency: r.currency,
    isCash: r.is_cash === 1,
    archived: r.archived_at !== null,
    balance: r.balance,
    openingBalance: r.opening_date === null ? null : { amount: r.opening_amount ?? 0, date: r.opening_date },
  }));
}

/** 所有付款帳戶的餘額，封存的排在最後（帳戶頁要列出它們，才能取消封存）。 */
export const listBalances = (db: D1Database) => queryBalances(db, null, "1 = 1");

/** 一個付款帳戶和它的餘額；until 見 queryBalances。找不到時回傳 404。 */
export async function requireBalance(db: D1Database, id: number, until: string | null = null): Promise<AccountBalance> {
  const [account] = await queryBalances(db, until, "a.id = ?", id);
  if (!account) throw new ApiError(404, "NOT_FOUND", "找不到這個付款帳戶");
  return account;
}

/** 付款帳戶的名稱不能重複（包含封存的），記帳頁和帳戶頁才分得出來。 */
async function assertNameFree(db: D1Database, name: string, exceptId: number | null): Promise<void> {
  const row = await db
    .prepare("SELECT 1 FROM accounts WHERE type = 'asset' AND name = ? AND id IS NOT ?")
    .bind(name, exceptId)
    .first();
  if (row) throw new ApiError(409, "DUPLICATE_ACCOUNT_NAME", `已經有叫「${name}」的付款帳戶`);
}

/** 新增付款帳戶，排在最後。 */
export async function createPaymentAccount(db: D1Database, input: NewPaymentAccount): Promise<AccountBalance> {
  await assertNameFree(db, input.name, null);
  const row = await db
    .prepare(
      `INSERT INTO accounts (type, name, icon, is_cash, sort_order)
       SELECT 'asset', ?1, ?2, ?3, COALESCE(MAX(sort_order), 0) + 1 FROM accounts WHERE type = 'asset'
       RETURNING id`,
    )
    .bind(input.name, input.isCash ? "wallet" : "landmark", input.isCash ? 1 : 0)
    .first<{ id: number }>();
  if (!row) throw new Error(`付款帳戶 ${input.name} 寫入失敗`);
  return requireBalance(db, row.id);
}

/** 改名、封存或取消封存。封存的付款帳戶不出現在記帳頁，舊交易照常顯示。 */
export async function updatePaymentAccount(db: D1Database, id: number, patch: PaymentAccountPatch): Promise<AccountBalance> {
  const current = await requireBalance(db, id);
  if (patch.name !== undefined) await assertNameFree(db, patch.name, id);
  if (patch.archived && !current.archived) {
    // 記帳頁至少要有一個付款帳戶可以選。
    const row = await db
      .prepare("SELECT COUNT(*) AS n FROM accounts WHERE type = 'asset' AND archived_at IS NULL")
      .first<{ n: number }>();
    if ((row?.n ?? 0) <= 1) throw new ApiError(409, "LAST_PAYMENT_ACCOUNT", "至少要留一個沒有封存的付款帳戶");
  }
  // 已經封存的再封存一次，保留原本的封存時間。
  const archiving = patch.archived !== undefined && patch.archived !== current.archived;
  await db
    .prepare(
      `UPDATE accounts SET name = COALESCE(?2, name),
              archived_at = CASE WHEN ?3 THEN ?4 ELSE archived_at END
       WHERE id = ?1`,
    )
    .bind(id, patch.name ?? null, archiving ? 1 : 0, patch.archived ? new Date().toISOString() : null)
    .run();
  return requireBalance(db, id);
}

async function equityAccountId(db: D1Database): Promise<number> {
  const row = await db.prepare("SELECT id FROM accounts WHERE type = 'equity' ORDER BY sort_order, id LIMIT 1").first<{ id: number }>();
  if (!row) throw new Error("沒有期初餘額的 equity 帳戶");
  return row.id;
}

/** 期初餘額交易的 id：一個付款帳戶一筆。兩個請求同時第一次設定時，後到的撞上主鍵，改成修改。 */
const openingTxId = (accountId: number) => `opening-balance-${accountId}`;

const isDuplicateId = (err: unknown) =>
  err instanceof Error && err.message.includes("UNIQUE constraint failed: transactions.id");

/**
 * 設定期初餘額和切換日：存成一筆期初餘額交易，付款帳戶 +金額、equity −金額，交易日是切換日。
 * 再次設定時修改同一筆，不會新增。不寫進月份彙總：月支出和月收入只看支出和收入小類。
 */
export async function setOpeningBalance(db: D1Database, id: number, input: OpeningBalanceInput): Promise<AccountBalance> {
  const { openingBalance } = await requireBalance(db, id);
  const postings: Posting[] = [
    { accountId: id, amount: input.amount },
    { accountId: await equityAccountId(db), amount: -input.amount },
  ];
  assertBalanced(postings);

  const txId = openingTxId(id);
  const now = new Date().toISOString();
  const after = { accountId: id, date: input.date, amount: input.amount };
  const insertPostings = postings.map((p) =>
    db.prepare("INSERT INTO postings (tx_id, account_id, amount) VALUES (?, ?, ?)").bind(txId, p.accountId, p.amount),
  );

  if (openingBalance) {
    await db.batch([
      db
        .prepare("UPDATE transactions SET date = ?, version = version + 1, updated_at = ? WHERE id = ?")
        .bind(input.date, now, txId),
      db.prepare("DELETE FROM postings WHERE tx_id = ?").bind(txId),
      ...insertPostings,
      ...auditChanges(db, txId, { accountId: id, ...openingBalance }, after, "修改", input.source, now),
    ]);
    return requireBalance(db, id);
  }
  try {
    await db.batch([
      db
        .prepare(
          `INSERT INTO transactions (id, kind, date, item, source, created_at, updated_at)
           VALUES (?, '${OPENING_BALANCE_KIND}', ?, '期初餘額', ?, ?, ?)`,
        )
        .bind(txId, input.date, input.source, now, now),
      ...insertPostings,
      ...auditChanges(db, txId, null, after, "新增", input.source, now),
    ]);
  } catch (err) {
    if (isDuplicateId(err)) return setOpeningBalance(db, id, input);
    throw err;
  }
  return requireBalance(db, id);
}
