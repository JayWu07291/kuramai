import { type Currency, estimate } from "./currency";
import { rateFor } from "./fx-rate";
import { ApiError } from "./errors";
import { applyFxCost, assertBalanced, type PostingRow as StoredRow, type Role, storedEntry, storedPosting } from "./postings";
import { OPENING_BALANCE_KIND } from "./transaction-kinds";

export type FxEntry = {
  txId: string;
  date: string;
  createdAt: string;
  opening: boolean;
  orig: number;
  fixed: number | null;
  moved?: number;
};

export type FxLeg = Omit<FxEntry, "moved"> & { accountId: number };

export type FxValue = { amount: number; rate: number | null; isEstimate: boolean };

export type FxState = { balance: number; rate: number | null; cost: number };

const cents = (v: number) => Math.round(v * 100);

export function valueAtCost(orig: number, state: FxState): { amount: number; rate: number } | null {
  const { rate } = state;
  if (rate === null) return null;
  const spent = -cents(orig);
  const balance = cents(state.balance);
  if (spent > balance) return null;
  return { amount: spent === balance ? -state.cost : estimate(cents(orig) / 100, rate), rate };
}

const byOrder = (a: FxEntry, b: FxEntry) =>
  a.date.localeCompare(b.date) ||
  Number(b.opening) - Number(a.opening) ||
  a.createdAt.localeCompare(b.createdAt) ||
  a.txId.localeCompare(b.txId);

export function revalue(
  entries: FxEntry[],
  market: (date: string) => number | null | undefined,
): { values: Map<string, FxValue>; before: Map<string, FxState>; missing: string[] } {
  const values = new Map<string, FxValue>();
  const before = new Map<string, FxState>();
  const missing = new Set<string>();
  let balance = 0;
  let cost = 0;
  for (const e of [...entries].sort(byOrder)) {
    const orig = cents(e.orig);
    const rate = balance > 0 && cost > 0 ? cost / (balance / 100) : null;
    const state: FxState = { balance: balance / 100, rate, cost };
    before.set(e.txId, state);
    const byCostOrMarket = (amount: number): FxValue => {
      const atCost = valueAtCost(amount, state);
      if (atCost) return { ...atCost, isEstimate: false };
      const marketRate = market(e.date);
      if (marketRate === undefined) missing.add(e.date);
      return { amount: marketRate == null ? 0 : estimate(amount, marketRate), rate: marketRate ?? null, isEstimate: true };
    };
    if (e.moved !== undefined) {
      values.set(e.txId, byCostOrMarket(e.moved));
      continue;
    }
    const value: FxValue =
      e.fixed !== null
        ? { amount: e.fixed, rate: orig === 0 ? null : e.fixed / (orig / 100), isEstimate: false }
        : byCostOrMarket(orig / 100);
    values.set(e.txId, value);
    balance += orig;
    cost += value.amount;
  }
  return { values, before, missing: [...missing] };
}

function groupBy<T>(items: T[], key: (item: T) => string): Map<string, T[]> {
  const groups = new Map<string, T[]>();
  for (const item of items) {
    const list = groups.get(key(item));
    if (list) list.push(item);
    else groups.set(key(item), [item]);
  }
  return groups;
}

const openingDates = (legs: FxLeg[]) => new Map(legs.filter((l) => l.opening).map((l) => [l.accountId, l.date]));

function entriesOf(legs: FxLeg[], openings: Map<number, string>): FxEntry[] {
  const byTx = groupBy(
    legs.filter((l) => l.date >= (openings.get(l.accountId) ?? "")),
    (l) => l.txId,
  );
  const entries: FxEntry[] = [];
  for (const [txId, group] of byTx) {
    const [first] = group;
    if (group.length === 1) {
      const { accountId: _accountId, ...entry } = first;
      entries.push(entry);
    } else {
      const moved = Math.max(...group.map((l) => l.orig));
      entries.push({ txId, date: first.date, createdAt: first.createdAt, opening: false, orig: 0, fixed: null, moved });
    }
  }
  return entries;
}

type PostingRow = StoredRow & { id: number; tx_id: string; kind: string; date: string; created_at: string };

const CURRENCY_ACCOUNTS = "SELECT id FROM accounts WHERE type = 'asset' AND currency = ?1";

const FINGERPRINT = `
  SELECT ':' || COALESCE(group_concat(part, ','), '') AS fp FROM (
    SELECT p.id || '/' || p.amount || '/' || IFNULL(p.fx_rate, '') || '/' || p.is_estimate || '/' || t.version AS part
    FROM postings p JOIN transactions t ON t.id = p.tx_id
    WHERE p.account_id IN (${CURRENCY_ACCOUNTS}) AND t.deleted_at IS NULL
    ORDER BY p.id
  )`;

export const isValued = (kind: string, orig: number) =>
  kind === "expense" || kind === "income" || kind === "cash_count" || (kind === "transfer" && orig < 0);

export const fxCostBusy = () => new ApiError(503, "FX_COST_BUSY", "同幣別的外幣帳戶剛好有別的變更，請稍後再試");

function legOf(row: PostingRow): FxLeg {
  const orig = row.orig_amount ?? 0;
  return {
    txId: row.tx_id,
    accountId: row.account_id,
    date: row.date,
    createdAt: row.created_at,
    opening: row.kind === OPENING_BALANCE_KIND,
    orig,
    fixed: isValued(row.kind, orig) ? null : row.amount,
  };
}

type StoredTx = { rows: PostingRow[]; roles: Role[] };

const legsIn = ({ rows, roles }: StoredTx, currency: Currency) =>
  rows.filter((r, i) => roles[i].fxLeg && r.account_currency === currency);

async function loadLegs(
  db: D1Database,
  currency: Currency,
): Promise<{ fingerprint: string; byTx: Map<string, StoredTx>; legs: FxLeg[] }> {
  const [fp, rows] = await db.batch([
    db.prepare(FINGERPRINT).bind(currency),
    db
      .prepare(
        `SELECT p.id, p.tx_id, p.account_id, a.type AS account_type, a.currency AS account_currency, p.amount,
                p.orig_currency, p.orig_amount, p.fx_rate, p.is_estimate, t.kind, t.date, t.created_at
         FROM postings p
         JOIN transactions t ON t.id = p.tx_id
         JOIN accounts a ON a.id = p.account_id
         WHERE t.deleted_at IS NULL AND p.tx_id IN (SELECT tx_id FROM postings WHERE account_id IN (${CURRENCY_ACCOUNTS}))
         ORDER BY p.id`,
      )
      .bind(currency),
  ]);
  const byTx = new Map<string, StoredTx>();
  for (const [txId, txRows] of groupBy(rows.results as PostingRow[], (p) => p.tx_id)) {
    byTx.set(txId, { rows: txRows, roles: storedEntry(txRows[0].kind, txRows).roles });
  }
  return {
    fingerprint: (fp.results[0] as { fp: string }).fp,
    byTx,
    legs: [...byTx.values()].flatMap((tx) => legsIn(tx, currency).map(legOf)),
  };
}

export type FxChange = { txId: string; legs: FxLeg[] };

export type Revalued = {
  txId: string;
  date: string;
  postings: { id: number; accountId: number; amount: number; previous: number }[];
  rate: number | null;
  isEstimate: boolean;
  audit: { field: "homeAmount" | "isEstimate"; oldValue: string; newValue: string }[];
};

export type Revaluation = {
  guard: D1PreparedStatement;
  own: FxValue | null;
  revalued: Revalued[];
};

export async function planRevaluation(db: D1Database, currency: Currency, change: FxChange | null): Promise<Revaluation> {
  const { fingerprint, byTx, legs: loaded } = await loadLegs(db, currency);
  const legs = [...loaded.filter((l) => l.txId !== change?.txId), ...(change?.legs ?? [])];
  const openings = openingDates(legs);
  for (const leg of change?.legs ?? []) {
    const since = openings.get(leg.accountId);
    const valued = leg.fixed === null || change!.legs.length > 1;
    if (valued && !leg.opening && since && leg.date < since) {
      throw new ApiError(400, "BEFORE_OPENING_DATE", `這個外幣帳戶的切換日是 ${since}，交易日不能比它早`);
    }
  }
  const entries = entriesOf(legs, openings);

  const rates = new Map<string, number | null>();
  let result = revalue(entries, (date) => rates.get(date));
  if (result.missing.length > 0) {
    for (const date of result.missing) rates.set(date, await rateFor(db, currency, date));
    result = revalue(entries, (date) => rates.get(date));
  }

  const revalued: Revalued[] = [];
  for (const e of entries) {
    if (e.fixed !== null || e.txId === change?.txId) continue;
    const value = result.values.get(e.txId);
    const tx = byTx.get(e.txId);
    if (!value || !tx) continue;
    const next = applyFxCost({ postings: tx.rows.map(storedPosting), roles: tx.roles }, value);
    const touched = tx.rows.flatMap((p, i) => {
      const changed =
        next[i].amount !== p.amount ||
        (p.orig_currency !== null && (next[i].foreign?.rate !== p.fx_rate || Number(next[i].isEstimate) !== p.is_estimate));
      return changed ? [{ id: p.id, accountId: p.account_id, amount: next[i].amount, previous: p.amount }] : [];
    });
    if (touched.length === 0) continue;
    assertBalanced(next);
    const [account] = legsIn(tx, currency);
    if (!account) continue;
    const amount = next[tx.rows.indexOf(account)].amount;
    const audit: Revalued["audit"] = [];
    if (account.amount !== amount) {
      audit.push({ field: "homeAmount", oldValue: String(Math.abs(account.amount)), newValue: String(Math.abs(amount)) });
    }
    if (account.is_estimate !== Number(value.isEstimate)) {
      audit.push({ field: "isEstimate", oldValue: String(account.is_estimate === 1), newValue: String(value.isEstimate) });
    }
    revalued.push({
      txId: e.txId,
      date: e.date,
      postings: touched,
      rate: value.rate,
      isEstimate: value.isEstimate,
      audit,
    });
  }

  const guard = db
    .prepare(`SELECT CASE WHEN fp = ?2 THEN 1 ELSE json(fp) END FROM (${FINGERPRINT})`)
    .bind(currency, fingerprint);
  const ownEntry = change && entries.find((e) => e.txId === change.txId);
  const own = ownEntry && ownEntry.fixed === null ? (result.values.get(ownEntry.txId) ?? null) : null;
  return { guard, own, revalued };
}

const PROBE = "\u0000probe";

export async function fxCostAt(
  db: D1Database,
  accountId: number,
  currency: Currency,
  date: string,
  txId: string | null,
): Promise<FxState> {
  const { byTx, legs } = await loadLegs(db, currency);
  const openings = openingDates(legs);
  const since = openings.get(accountId);
  if (since && date < since) return { balance: 0, rate: null, cost: 0 };
  const createdAt = (txId !== null && byTx.get(txId)?.rows[0]?.created_at) || new Date().toISOString();
  const probe: FxEntry = { txId: PROBE, date, createdAt, opening: false, orig: 0, fixed: 0 };
  const { before } = revalue([...entriesOf(legs.filter((l) => l.txId !== txId), openings), probe], () => null);
  return before.get(PROBE) ?? { balance: 0, rate: null, cost: 0 };
}
