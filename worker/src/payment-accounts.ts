import type { PaymentAccount } from "./accounts";
import { type Currency, HOME_CURRENCY } from "./currency";
import { ApiError, validationError } from "./errors";
import { OPENING_BALANCES, writeLedger } from "./ledger-write";
import { encode } from "./postings";
import { OPENING_BALANCE_KIND, type Source } from "./transaction-kinds";

export type AccountBalance = PaymentAccount & {
  archived: boolean;
  balance: number;
  openingBalance: { amount: number; origAmount: number | null; date: string } | null;
  foreign: { amount: number; rate: number | null } | null;
};

export type NewPaymentAccount = { name: string; isCash: boolean; currency: Currency };

export type PaymentAccountPatch = { name?: string; archived?: boolean };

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

async function queryBalances(
  db: D1Database,
  until: string | null,
  include: (row: { id: number }) => boolean,
  exclude: string | null = null,
): Promise<AccountBalance[]> {
  const { results } = await db
    .prepare(
      `WITH opening AS (${OPENING_BALANCES}),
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
  const pools = new Map<string, { cost: number; orig: number }>();
  for (const r of results) {
    const pool = pools.get(r.currency) ?? { cost: 0, orig: 0 };
    pools.set(r.currency, { cost: pool.cost + r.balance, orig: pool.orig + r.orig_balance });
  }
  return results.filter(include).map((r) => {
    const foreign = r.currency !== HOME_CURRENCY;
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
      balance: rate === null ? r.balance : Math.round(origBalance * rate),
      openingBalance:
        r.opening_date === null
          ? null
          : { amount: r.opening_amount ?? 0, origAmount: foreign ? (r.opening_orig ?? 0) : null, date: r.opening_date },
      foreign: foreign ? { amount: origBalance, rate } : null,
    };
  });
}

export const listBalances = (db: D1Database) => queryBalances(db, null, () => true);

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

async function assertNameFree(db: D1Database, name: string, exceptId: number | null): Promise<void> {
  const row = await db
    .prepare("SELECT 1 FROM accounts WHERE type = 'asset' AND name = ? AND id IS NOT ?")
    .bind(name, exceptId)
    .first();
  if (row) throw new ApiError(409, "DUPLICATE_ACCOUNT_NAME", `已經有叫「${name}」的付款帳戶`);
}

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

export async function updatePaymentAccount(db: D1Database, id: number, patch: PaymentAccountPatch): Promise<AccountBalance> {
  const current = await requireBalance(db, id);
  if (patch.name !== undefined) await assertNameFree(db, patch.name, id);
  if (patch.archived && !current.archived) {
    const row = await db
      .prepare("SELECT COUNT(*) AS n FROM accounts WHERE type = 'asset' AND archived_at IS NULL")
      .first<{ n: number }>();
    if ((row?.n ?? 0) <= 1) throw new ApiError(409, "LAST_PAYMENT_ACCOUNT", "至少要留一個沒有封存的付款帳戶");
  }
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

const openingTxId = (accountId: number) => `opening-balance-${accountId}`;

export async function setOpeningBalance(
  db: D1Database,
  id: number,
  input: OpeningBalanceInput,
  retried = false,
): Promise<AccountBalance> {
  const txId = openingTxId(id);
  const result = await writeLedger(db, async () => {
    const version = await db.prepare("SELECT version FROM transactions WHERE id = ?").bind(txId).first<number>("version");
    const account = await requireBalance(db, id);
    const currency = account.currency as Currency;
    const foreign = currency !== HOME_CURRENCY;
    if (foreign && input.origAmount === null) throw validationError("外幣帳戶的期初餘額要同時給原幣金額和台幣成本");
    if (!foreign && input.origAmount !== null) throw validationError("台幣帳戶的期初餘額沒有原幣金額");
    const orig = input.origAmount;
    const entry = encode({
      kind: OPENING_BALANCE_KIND,
      account: { id, currency },
      equityId: await equityAccountId(db),
      amount: input.amount,
      origAmount: orig,
    });
    const header = { kind: OPENING_BALANCE_KIND, date: input.date, item: "期初餘額", note: null, paymentMethod: null, actualAmount: null };
    const common = { txId, source: input.source, header, entry };
    if (!account.openingBalance || version === null) return { write: { op: "create", ...common }, context: null };
    return { write: { op: "update", ...common, version, versionFrom: "request" }, context: null };
  });
  if (result.outcome === "exists") {
    if (retried) throw new Error(`帳戶 ${id} 的期初餘額交易已經存在，卻讀不到期初餘額`);
    return setOpeningBalance(db, id, input, true);
  }
  return requireBalance(db, id);
}
