import type { PaymentAccount } from "./accounts";
import { auditChanges } from "./audit";
import { type Currency, HOME_CURRENCY } from "./currency";
import { ApiError, validationError } from "./errors";
import { fxCostBusy, planRevaluation } from "./fx-cost";
import { assertBalanced, type Posting } from "./postings";
import { FX_RETRIES, isGuardFailure } from "./ledger-write";
import { OPENING_BALANCE_KIND, type Source } from "./transaction-kinds";

/** 帳戶頁的一列：付款帳戶和它的餘額。 */
export type AccountBalance = PaymentAccount & {
  archived: boolean;
  /**
   * 期初餘額加上切換日當天和之後的分錄；沒設期初餘額時是所有分錄的加總。外幣帳戶是台幣成本 = 原幣餘額 × 這個幣別的
   * 換匯成本，四捨五入到元，所以同幣別帳戶加起來可能和分錄的加總差一兩元；這個幣別沒有換匯成本時是分錄的加總。
   */
  balance: number;
  /** 期初餘額和切換日（期初餘額交易的交易日）。外幣帳戶的 origAmount 是期初的原幣金額，台幣帳戶是 null。 */
  openingBalance: { amount: number; origAmount: number | null; date: string } | null;
  /**
   * 外幣帳戶的原幣餘額（原幣金額的加總，和 balance 同一段期間）和這個幣別的換匯成本（同幣別所有外幣帳戶的
   * 台幣成本加總 ÷ 原幣餘額加總）；這個幣別的原幣餘額不是正的時沒有換匯成本。台幣帳戶是 null。
   */
  foreign: { amount: number; rate: number | null } | null;
};

/** 新增付款帳戶；幣別建立後不能修改。外幣帳戶可以是現金帳戶或銀行帳戶（外幣存款）。 */
export type NewPaymentAccount = { name: string; isCash: boolean; currency: Currency };

export type PaymentAccountPatch = { name?: string; archived?: boolean };

/** amount 是台幣金額；外幣帳戶另外帶原幣金額 origAmount，amount 是它的台幣成本。 */
export type OpeningBalanceInput = { amount: number; origAmount: number | null; date: string; source: Source };

type BalanceRow = {
  id: number;
  name: string;
  icon: string | null;
  currency: string;
  is_cash: number;
  archived_at: string | null;
  balance: number;
  orig_balance: number;
  opening_amount: number | null;
  opening_orig: number | null;
  opening_date: string | null;
};

/** 每個付款帳戶的期初餘額交易：期初餘額記在付款帳戶那一邊的分錄上。 */
const OPENING = `
  SELECT t.date, p.account_id, p.amount, p.orig_amount
  FROM transactions t
  JOIN postings p ON p.tx_id = t.id
  JOIN accounts a ON a.id = p.account_id AND a.type = 'asset'
  WHERE t.kind = '${OPENING_BALANCE_KIND}' AND t.deleted_at IS NULL`;

/**
 * until 是 YYYY-MM-DD 時，餘額只算到那天為止（現金盤點的帳上餘額）；null 時算全部。exclude 是不算進去的交易
 * （修改盤點時的那筆盤點自己）。include 挑出要回傳的帳戶：換匯成本要看同幣別的所有外幣帳戶，所以全部讀出來再挑。
 */
async function queryBalances(
  db: D1Database,
  until: string | null,
  include: (row: { id: number }) => boolean,
  exclude: string | null = null,
): Promise<AccountBalance[]> {
  const { results } = await db
    .prepare(
      `WITH opening AS (${OPENING}),
       sums AS (
         SELECT p.account_id, SUM(p.amount) AS balance, SUM(p.orig_amount) AS orig_balance
         FROM postings p
         JOIN transactions t ON t.id = p.tx_id
         LEFT JOIN opening o ON o.account_id = p.account_id
         WHERE t.deleted_at IS NULL AND (o.date IS NULL OR t.date >= o.date) AND (?1 IS NULL OR t.date <= ?1)
           AND (?2 IS NULL OR t.id != ?2)
         GROUP BY p.account_id
       )
       SELECT a.id, a.name, a.icon, a.currency, a.is_cash, a.archived_at,
              o.amount AS opening_amount, o.orig_amount AS opening_orig, o.date AS opening_date,
              COALESCE(s.balance, 0) AS balance, COALESCE(s.orig_balance, 0) AS orig_balance
       FROM accounts a
       LEFT JOIN opening o ON o.account_id = a.id
       LEFT JOIN sums s ON s.account_id = a.id
       WHERE a.type = 'asset'
       ORDER BY a.archived_at IS NOT NULL, a.sort_order, a.id`,
    )
    .bind(until, exclude)
    .all<BalanceRow>();
  // 同一個幣別的外幣帳戶共用一個換匯成本：這個幣別所有帳戶的台幣成本加總 ÷ 原幣餘額加總。
  const pools = new Map<string, { cost: number; orig: number }>();
  for (const r of results) {
    const pool = pools.get(r.currency) ?? { cost: 0, orig: 0 };
    pools.set(r.currency, { cost: pool.cost + r.balance, orig: pool.orig + r.orig_balance });
  }
  return results.filter(include).map((r) => {
    const foreign = r.currency !== HOME_CURRENCY;
    // 美元有兩位小數，加總後消掉浮點誤差。
    const origBalance = Math.round(r.orig_balance * 100) / 100;
    const pool = pools.get(r.currency)!;
    const poolOrig = Math.round(pool.orig * 100) / 100;
    const rate = foreign && poolOrig > 0 && pool.cost > 0 ? pool.cost / poolOrig : null;
    return {
      id: r.id,
      name: r.name,
      icon: r.icon,
      currency: r.currency,
      isCash: r.is_cash === 1,
      archived: r.archived_at !== null,
      // 外幣帳戶的台幣成本 = 原幣餘額 × 這個幣別的換匯成本；沒有換匯成本時是分錄的加總。
      balance: rate === null ? r.balance : Math.round(origBalance * rate),
      openingBalance:
        r.opening_date === null
          ? null
          : { amount: r.opening_amount ?? 0, origAmount: foreign ? (r.opening_orig ?? 0) : null, date: r.opening_date },
      foreign: foreign ? { amount: origBalance, rate } : null,
    };
  });
}

/** 所有付款帳戶的餘額，封存的排在最後（帳戶頁要列出它們，才能取消封存）。 */
export const listBalances = (db: D1Database) => queryBalances(db, null, () => true);

/** 一個付款帳戶和它的餘額；until、exclude 見 queryBalances。找不到時回傳 404。 */
export async function requireBalance(
  db: D1Database,
  id: number,
  until: string | null = null,
  exclude: string | null = null,
): Promise<AccountBalance> {
  const [account] = await queryBalances(db, until, (r) => r.id === id, exclude);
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
      `INSERT INTO accounts (type, name, icon, is_cash, currency, sort_order)
       SELECT 'asset', ?1, ?2, ?3, ?4, COALESCE(MAX(sort_order), 0) + 1 FROM accounts WHERE type = 'asset'
       RETURNING id`,
    )
    .bind(input.name, input.isCash ? "wallet" : "landmark", input.isCash ? 1 : 0, input.currency)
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
 * 外幣帳戶的付款帳戶那邊另外記原幣金額，期初餘額是換匯成本的起點，切換日之後的付款跟著重算。
 */
export async function setOpeningBalance(
  db: D1Database,
  id: number,
  input: OpeningBalanceInput,
  attempt = 1,
): Promise<AccountBalance> {
  const account = await requireBalance(db, id);
  const currency = account.currency as Currency;
  const foreign = currency !== HOME_CURRENCY;
  if (foreign && input.origAmount === null) throw validationError("外幣帳戶的期初餘額要同時給原幣金額和台幣成本");
  if (!foreign && input.origAmount !== null) throw validationError("台幣帳戶的期初餘額沒有原幣金額");
  const postings: Posting[] = [
    { accountId: id, amount: input.amount },
    { accountId: await equityAccountId(db), amount: -input.amount },
  ];
  assertBalanced(postings);

  const txId = openingTxId(id);
  const now = new Date().toISOString();
  const orig = input.origAmount;
  const after = { accountId: id, date: input.date, amount: input.amount, ...(foreign && { origAmount: orig }) };
  const insertPostings = postings.map((p) => {
    const onAccount = foreign && p.accountId === id;
    return db
      .prepare("INSERT INTO postings (tx_id, account_id, amount, orig_currency, orig_amount, fx_rate) VALUES (?, ?, ?, ?, ?, ?)")
      .bind(
        txId,
        p.accountId,
        p.amount,
        onAccount ? currency : null,
        onAccount ? orig : null,
        onAccount && orig ? input.amount / orig : null,
      );
  });
  const leg = { txId, accountId: id, date: input.date, createdAt: now, opening: true, orig: orig ?? 0, fixed: input.amount };
  const fx = foreign ? await planRevaluation(db, currency, { txId, legs: [leg] }, input.source, now) : null;
  const guards = fx ? [fx.guard] : [];
  const revaluations = fx?.statements ?? [];

  try {
    if (account.openingBalance) {
      const { origAmount, ...before } = account.openingBalance;
      await db.batch([
        ...guards,
        db
          .prepare("UPDATE transactions SET date = ?, version = version + 1, updated_at = ? WHERE id = ?")
          .bind(input.date, now, txId),
        db.prepare("DELETE FROM postings WHERE tx_id = ?").bind(txId),
        ...insertPostings,
        ...auditChanges(db, txId, { accountId: id, ...before, ...(foreign && { origAmount }) }, after, "修改", input.source, now),
        ...revaluations,
      ]);
    } else {
      await db.batch([
        ...guards,
        db
          .prepare(
            `INSERT INTO transactions (id, kind, date, item, source, created_at, updated_at)
             VALUES (?, '${OPENING_BALANCE_KIND}', ?, '期初餘額', ?, ?, ?)`,
          )
          .bind(txId, input.date, input.source, now, now),
        ...insertPostings,
        ...auditChanges(db, txId, null, after, "新增", input.source, now),
        ...revaluations,
      ]);
    }
  } catch (err) {
    if (isGuardFailure(err) && attempt >= FX_RETRIES) throw fxCostBusy();
    if (isDuplicateId(err) || isGuardFailure(err)) return setOpeningBalance(db, id, input, attempt + 1);
    throw err;
  }
  return requireBalance(db, id);
}
