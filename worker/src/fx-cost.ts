import { type AuditActor, auditRow } from "./audit";
import { type Currency, estimate } from "./currency";
import { rateFor } from "./fx";
import { ApiError } from "./errors";
import { addToMonthlySummary } from "./summary";
import { assertBalanced } from "./postings";
import { isGuardFailure, OPENING_BALANCE_KIND } from "./transactions";

/**
 * 外幣帳戶上的一筆分錄，依交易日、同一天依建立時間排序後重算換匯成本（GLOSSARY「換匯成本」）。
 * 期初餘額排在切換日當天的最前面。
 */
export type FxEntry = {
  txId: string;
  date: string;
  createdAt: string;
  opening: boolean;
  /** 帳戶那一邊的原幣金額，流入為正。 */
  orig: number;
  /** 台幣金額固定的分錄（期初餘額、換入外幣的兌換）；null 表示依換匯成本計算（付款、換回台幣、現金盤點）。 */
  fixed: number | null;
};

/** 帳戶那一邊的台幣金額（流入為正）、用的匯率，以及是不是改用市場匯率估算的。匯率是 null 表示市場匯率還沒抓到。 */
export type FxValue = { amount: number; rate: number | null; isEstimate: boolean };

/** 某筆分錄之前的原幣餘額和換匯成本；原幣餘額或台幣成本不是正的時沒有換匯成本。 */
export type FxState = { balance: number; rate: number | null };

const cents = (v: number) => Math.round(v * 100);

const byOrder = (a: FxEntry, b: FxEntry) =>
  a.date.localeCompare(b.date) ||
  Number(b.opening) - Number(a.opening) ||
  a.createdAt.localeCompare(b.createdAt) ||
  a.txId.localeCompare(b.txId);

/**
 * 移動加權平均：依序走過分錄，原幣餘額和台幣成本各自加總，換匯成本 = 台幣成本 ÷ 原幣餘額。
 * 付款依付款之前的換匯成本換算；剛好用完時直接扣掉剩下的台幣成本，才不會留下進位的零頭。
 * 沒有換匯紀錄或原幣餘額不夠時，改用交易日的市場匯率估算（market 回傳 undefined 表示還沒查，記在 missing）。
 * before 是每筆分錄之前的狀態。
 */
export function revalue(
  entries: FxEntry[],
  market: (date: string) => number | null | undefined,
): { values: Map<string, FxValue>; before: Map<string, FxState>; missing: string[] } {
  const values = new Map<string, FxValue>();
  const before = new Map<string, FxState>();
  const missing = new Set<string>();
  let balance = 0; // 原幣餘額，以分計，避免美元的小數累積誤差。
  let cost = 0;
  for (const e of [...entries].sort(byOrder)) {
    const orig = cents(e.orig);
    const rate = balance > 0 && cost > 0 ? cost / (balance / 100) : null;
    before.set(e.txId, { balance: balance / 100, rate });
    let value: FxValue;
    if (e.fixed !== null) {
      value = { amount: e.fixed, rate: orig === 0 ? null : e.fixed / (orig / 100), isEstimate: false };
    } else if (rate !== null && (orig > 0 || -orig <= balance)) {
      const amount = -orig === balance ? -cost : estimate(orig / 100, rate);
      value = { amount, rate, isEstimate: false };
    } else {
      const marketRate = market(e.date);
      if (marketRate === undefined) missing.add(e.date);
      value = { amount: marketRate == null ? 0 : estimate(orig / 100, marketRate), rate: marketRate ?? null, isEstimate: true };
    }
    values.set(e.txId, value);
    balance += orig;
    cost += value.amount;
  }
  return { values, before, missing: [...missing] };
}

type PostingRow = {
  id: number;
  tx_id: string;
  account_id: number;
  account_type: string;
  amount: number;
  orig_currency: string | null;
  orig_amount: number | null;
  fx_rate: number | null;
  is_estimate: number;
  kind: string;
  date: string;
  created_at: string;
};

/**
 * 帳戶分錄的指紋：每筆分錄的 id、台幣金額、匯率、估算標記和交易版本，依分錄 id 串起來。
 * 重算是先讀分錄再寫，放在 batch 第一個的 guard 比對指紋，讀完到寫入之間有別的請求改了這個帳戶
 * （新增、刪除、修改，或另一個重算只改了匯率或估算標記），就讓整個 batch 失敗（見 isGuardFailure）。
 * 開頭的冒號讓指紋不是合法的 JSON，json() 才會失敗。
 */
const FINGERPRINT = `
  SELECT ':' || COALESCE(group_concat(part, ','), '') AS fp FROM (
    SELECT p.id || '/' || p.amount || '/' || IFNULL(p.fx_rate, '') || '/' || p.is_estimate || '/' || t.version AS part
    FROM postings p JOIN transactions t ON t.id = p.tx_id
    WHERE p.account_id = ?1 AND t.deleted_at IS NULL
    ORDER BY p.id
  )`;

/**
 * 外幣帳戶上的分錄是不是依換匯成本計算：付款、現金盤點，和換回台幣的兌換（原幣流出）。
 * 期初餘額和換入外幣的兌換台幣金額固定。
 */
export const isValued = (kind: string, orig: number) =>
  kind === "expense" || kind === "cash_count" || (kind === "transfer" && orig < 0);

/** 換匯成本的 guard 一直被別的請求搶先（重試用完）：回 503，同步模組會稍後重送。 */
export const fxCostBusy = () => new ApiError(503, "FX_COST_BUSY", "這個外幣帳戶剛好有別的變更，請稍後再試");

/** 帳戶分錄在重算裡的角色：台幣金額固定，或依換匯成本計算。 */
function entryOf(account: PostingRow, accountId: number): FxEntry {
  const orig = account.orig_amount ?? 0;
  const valued = isValued(account.kind, orig);
  return {
    txId: account.tx_id,
    date: account.date,
    createdAt: account.created_at,
    opening: account.kind === OPENING_BALANCE_KIND && account.account_id === accountId,
    orig,
    fixed: valued ? null : account.amount,
  };
}

/**
 * 外幣帳戶上每筆沒刪除的交易（含全部分錄）、重算用的分錄，以及帳戶分錄的指紋。
 * 放在同一個 batch 讀，指紋和分錄才是同一個時間點的。
 */
async function loadEntries(
  db: D1Database,
  accountId: number,
): Promise<{ fingerprint: string; byTx: Map<string, PostingRow[]>; entries: FxEntry[] }> {
  const [fp, rows] = await db.batch([
    db.prepare(FINGERPRINT).bind(accountId),
    db
      .prepare(
        `SELECT p.id, p.tx_id, p.account_id, a.type AS account_type, p.amount, p.orig_currency, p.orig_amount,
                p.fx_rate, p.is_estimate, t.kind, t.date, t.created_at
         FROM postings p
         JOIN transactions t ON t.id = p.tx_id
         JOIN accounts a ON a.id = p.account_id
         WHERE t.deleted_at IS NULL AND p.tx_id IN (SELECT tx_id FROM postings WHERE account_id = ?1)
         ORDER BY p.id`,
      )
      .bind(accountId),
  ]);
  const byTx = new Map<string, PostingRow[]>();
  for (const row of rows.results as PostingRow[]) {
    const list = byTx.get(row.tx_id);
    if (list) list.push(row);
    else byTx.set(row.tx_id, [row]);
  }
  const entries: FxEntry[] = [];
  for (const postings of byTx.values()) {
    const account = postings.find((p) => p.account_id === accountId);
    if (account) entries.push(entryOf(account, accountId));
  }
  return { fingerprint: (fp.results[0] as { fp: string }).fp, byTx, entries };
}

/** 切換日之前的舊交易不重算：有期初餘額時只留切換日當天和之後的。 */
function sinceOpening(entries: FxEntry[]): FxEntry[] {
  const opening = entries.find((e) => e.opening);
  return opening ? entries.filter((e) => e.date >= opening.date) : entries;
}

/** 寫入外幣帳戶的交易：entry 是這筆交易在帳戶上的新樣子，null 表示交易不再記在這個帳戶上（刪除、改帳戶）。 */
export type FxChange = { txId: string; entry: FxEntry | null };

export type Revaluation = {
  /** 放在 batch 最前面。 */
  guard: D1PreparedStatement;
  /** 寫入的交易本身依換匯成本算出的金額；台幣金額固定或不再記在帳戶上時是 null。 */
  own: FxValue | null;
  /** 帳戶裡其他要重算的交易：改分錄、月份彙總和稽核紀錄。 */
  statements: D1PreparedStatement[];
};

/**
 * 外幣帳戶有交易新增、修改或刪除時，帳戶裡依換匯成本計算的交易全部依序重算，回傳要和那筆交易放在
 * 同一個 D1 batch 的語句。重算過金額變了的交易改分錄（小類那邊跟著改，分錄加總仍為 0）、更新月份彙總，
 * 並寫一列稽核紀錄，原因是「換匯成本重算」。切換日之前的舊交易不重算。
 */
export async function planRevaluation(
  db: D1Database,
  accountId: number,
  currency: Currency,
  change: FxChange | null,
  actor: AuditActor,
  now: string,
): Promise<Revaluation> {
  const { fingerprint, byTx, entries: loaded } = await loadEntries(db, accountId);
  // 切換日之前的交易不算換匯成本，依換匯成本計算的交易記在那之前會算不出台幣金額。
  const opening = loaded.find((e) => e.opening && e.txId !== change?.txId) ?? (change?.entry?.opening ? change.entry : undefined);
  if (change?.entry && change.entry.fixed === null && opening && change.entry.date < opening.date) {
    throw new ApiError(400, "BEFORE_OPENING_DATE", `這個外幣帳戶的切換日是 ${opening.date}，交易日不能比它早`);
  }
  const entries = sinceOpening([
    ...loaded.filter((e) => e.txId !== change?.txId),
    ...(change?.entry ? [change.entry] : []),
  ]);

  const rates = new Map<string, number | null>();
  let result = revalue(entries, (date) => rates.get(date));
  if (result.missing.length > 0) {
    for (const date of result.missing) rates.set(date, await rateFor(db, currency, date));
    result = revalue(entries, (date) => rates.get(date));
  }

  const statements: D1PreparedStatement[] = [];
  for (const e of entries) {
    if (e.fixed !== null || e.txId === change?.txId) continue;
    const value = result.values.get(e.txId);
    const postings = byTx.get(e.txId);
    const account = postings?.find((p) => p.account_id === accountId);
    // 依換匯成本計算的交易只有一個不是付款帳戶的分錄（小類、未記錄的現金支出或匯兌損益），差額都由它吸收。
    const plug = postings?.find((p) => p.account_type !== "asset");
    if (!value || !postings || !account || !plug) continue;
    if (account.amount === value.amount && account.fx_rate === value.rate && account.is_estimate === Number(value.isEstimate)) {
      continue;
    }
    const otherAssets = postings.filter((p) => p.account_type === "asset" && p.id !== account.id).reduce((s, p) => s + p.amount, 0);
    const plugAmount = -(value.amount + otherAssets);
    const next = (p: PostingRow) => (p.id === account.id ? value.amount : p.id === plug.id ? plugAmount : p.amount);
    assertBalanced(postings.map((p) => ({ accountId: p.account_id, amount: next(p) })));
    const changed = [account, plug].filter((p) => next(p) !== p.amount);
    statements.push(
      db
        .prepare("UPDATE postings SET amount = ?2, fx_rate = ?3, is_estimate = ?4 WHERE id = ?1")
        .bind(account.id, value.amount, value.rate, value.isEstimate ? 1 : 0),
      db
        .prepare(
          `UPDATE postings SET amount = ?2,
                  fx_rate = CASE WHEN orig_currency IS NULL THEN fx_rate ELSE ?3 END,
                  is_estimate = CASE WHEN orig_currency IS NULL THEN is_estimate ELSE ?4 END
           WHERE id = ?1`,
        )
        .bind(plug.id, plugAmount, value.rate, value.isEstimate ? 1 : 0),
      ...addToMonthlySummary(db, e.date, changed.map((p) => ({ accountId: p.account_id, amount: next(p) - p.amount }))),
    );
    if (account.amount !== value.amount) {
      statements.push(
        auditRow(db, e.txId, "homeAmount", String(Math.abs(account.amount)), String(Math.abs(value.amount)), "換匯成本重算", actor, now),
      );
    }
    if (account.is_estimate !== Number(value.isEstimate)) {
      statements.push(
        auditRow(db, e.txId, "isEstimate", String(account.is_estimate === 1), String(value.isEstimate), "換匯成本重算", actor, now),
      );
    }
  }

  const guard = db
    .prepare(`SELECT CASE WHEN fp = ?2 THEN 1 ELSE json(fp) END FROM (${FINGERPRINT})`)
    .bind(accountId, fingerprint);
  const own = change?.entry && change.entry.fixed === null ? (result.values.get(change.txId) ?? null) : null;
  return { guard, own, statements };
}

/**
 * 外幣帳戶上還沒抓到市場匯率的估算（原幣餘額不夠、又抓不到匯率時先記 0）：整個帳戶重算一次，
 * 那筆估算和之後依換匯成本計算的付款一起更新。稽核紀錄的操作者是系統。
 * 別的請求同時改了帳戶時 guard 讓 batch 失敗，留到下次讀取再補。
 */
export async function fillPendingFxCosts(db: D1Database): Promise<void> {
  const { results } = await db
    .prepare(
      `SELECT DISTINCT a.id, a.currency
       FROM postings p
       JOIN transactions t ON t.id = p.tx_id
       JOIN accounts a ON a.id = p.account_id
       WHERE p.is_estimate = 1 AND p.fx_rate IS NULL AND t.deleted_at IS NULL
         AND a.type = 'asset' AND a.currency != 'TWD'`,
    )
    .all<{ id: number; currency: Currency }>();
  for (const account of results) {
    const plan = await planRevaluation(db, account.id, account.currency, null, "system", new Date().toISOString());
    if (plan.statements.length === 0) continue;
    try {
      await db.batch([plan.guard, ...plan.statements]);
    } catch (err) {
      if (!isGuardFailure(err)) throw err;
    }
  }
}

/** 探針：fxCostAt 插進去看狀態的假分錄，id 不會和交易的 UUID 撞。 */
const PROBE = "\u0000probe";

/**
 * 外幣帳戶在交易日之前的原幣餘額和換匯成本，記帳頁顯示「≈ NT$2,504・換匯成本」用。
 * 新的交易排在交易日當天最後；編輯時（txId）排在那筆交易原本的位置，也不算它自己。
 * 交易日早於切換日時沒有換匯成本。
 */
export async function fxCostAt(db: D1Database, accountId: number, date: string, txId: string | null): Promise<FxState> {
  const { byTx, entries } = await loadEntries(db, accountId);
  const opening = entries.find((e) => e.opening);
  if (opening && date < opening.date) return { balance: 0, rate: null };
  const createdAt = (txId !== null && byTx.get(txId)?.[0]?.created_at) || new Date().toISOString();
  const probe: FxEntry = { txId: PROBE, date, createdAt, opening: false, orig: 0, fixed: 0 };
  // 只要探針之前的狀態，市場匯率不用真的查。
  const { before } = revalue([...sinceOpening(entries).filter((e) => e.txId !== txId), probe], () => null);
  return before.get(PROBE) ?? { balance: 0, rate: null };
}
