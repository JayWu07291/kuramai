import { type AuditActor, auditRow } from "./audit";
import { type Currency, estimate } from "./currency";
import { rateFor } from "./fx";
import { ApiError } from "./errors";
import { addToMonthlySummary } from "./summary";
import { assertBalanced } from "./postings";
import { isGuardFailure, OPENING_BALANCE_KIND } from "./transactions";

/**
 * 一個幣別裡的一筆交易，依交易日、同一天依建立時間排序後重算換匯成本（GLOSSARY「換匯成本」）。
 * 同一個幣別的所有外幣帳戶合起來算一個換匯成本。期初餘額排在切換日當天的最前面。
 */
export type FxEntry = {
  txId: string;
  date: string;
  createdAt: string;
  opening: boolean;
  /** 外幣帳戶那一邊的原幣金額，流入為正。 */
  orig: number;
  /** 台幣金額固定的分錄（期初餘額、換入外幣的兌換）；null 表示依換匯成本計算（付款、收入、換回台幣、現金盤點、同幣別的轉帳）。 */
  fixed: number | null;
  /**
   * 同幣別外幣帳戶之間的轉帳轉過去的原幣金額（正的），這時 orig 是 0：錢只是換了帳戶，
   * 這個幣別的原幣總額和台幣成本都不變，台幣金額依當下的換匯成本換算。其他交易沒有這個欄位。
   */
  moved?: number;
};

/** 外幣帳戶上的一邊分錄：先依帳戶的切換日篩選，再依交易合併成 FxEntry（見 entriesOf）。 */
export type FxLeg = Omit<FxEntry, "moved"> & { accountId: number };

/**
 * 帳戶那一邊的台幣金額（流入為正）、用的匯率，以及是不是改用市場匯率估算的。匯率是 null 表示市場匯率還沒抓到。
 * 同幣別的轉帳是轉過去的原幣金額換算的台幣（正的）。
 */
export type FxValue = { amount: number; rate: number | null; isEstimate: boolean };

/** 某筆交易之前這個幣別的原幣餘額和換匯成本；原幣餘額或台幣成本不是正的時沒有換匯成本。 */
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
    const byMarket = (amount: number): FxValue => {
      const marketRate = market(e.date);
      if (marketRate === undefined) missing.add(e.date);
      return { amount: marketRate == null ? 0 : estimate(amount, marketRate), rate: marketRate ?? null, isEstimate: true };
    };
    if (e.moved !== undefined) {
      values.set(e.txId, rate !== null ? { amount: estimate(e.moved, rate), rate, isEstimate: false } : byMarket(e.moved));
      continue;
    }
    let value: FxValue;
    if (e.fixed !== null) {
      value = { amount: e.fixed, rate: orig === 0 ? null : e.fixed / (orig / 100), isEstimate: false };
    } else if (rate !== null && (orig > 0 || -orig <= balance)) {
      const amount = -orig === balance ? -cost : estimate(orig / 100, rate);
      value = { amount, rate, isEstimate: false };
    } else {
      value = byMarket(orig / 100);
    }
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

/** 每個外幣帳戶的切換日（期初餘額的交易日）。 */
const openingDates = (legs: FxLeg[]) => new Map(legs.filter((l) => l.opening).map((l) => [l.accountId, l.date]));

/**
 * 依交易合併成重算用的分錄：只有一邊在這個幣別的就是那一邊；兩邊都在的是同幣別外幣帳戶之間的轉帳。
 * 切換日之前的舊交易不重算：早於那個帳戶切換日的那一邊不算。同幣別的轉帳只剩一邊時當成一般的流出或流入，
 * 例如轉入帳戶之後才設的切換日晚於轉帳，轉過去的錢已經算在它的期初餘額裡，轉出那邊照樣要算出去。
 */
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

type PostingRow = {
  id: number;
  tx_id: string;
  account_id: number;
  account_type: string;
  account_currency: string;
  amount: number;
  orig_currency: string | null;
  orig_amount: number | null;
  fx_rate: number | null;
  is_estimate: number;
  kind: string;
  date: string;
  created_at: string;
};

/** 這個幣別的外幣帳戶（共用一個換匯成本）。 */
const CURRENCY_ACCOUNTS = "SELECT id FROM accounts WHERE type = 'asset' AND currency = ?1";

/**
 * 這個幣別所有外幣帳戶分錄的指紋：每筆分錄的 id、台幣金額、匯率、估算標記和交易版本，依分錄 id 串起來。
 * 重算是先讀分錄再寫，放在 batch 第一個的 guard 比對指紋，讀完到寫入之間有別的請求改了同幣別的任何一個帳戶
 * （新增、刪除、修改，或另一個重算只改了匯率或估算標記），就讓整個 batch 失敗（見 isGuardFailure）。
 * 開頭的冒號讓指紋不是合法的 JSON，json() 才會失敗。
 */
const FINGERPRINT = `
  SELECT ':' || COALESCE(group_concat(part, ','), '') AS fp FROM (
    SELECT p.id || '/' || p.amount || '/' || IFNULL(p.fx_rate, '') || '/' || p.is_estimate || '/' || t.version AS part
    FROM postings p JOIN transactions t ON t.id = p.tx_id
    WHERE p.account_id IN (${CURRENCY_ACCOUNTS}) AND t.deleted_at IS NULL
    ORDER BY p.id
  )`;

/**
 * 外幣帳戶上的分錄是不是依換匯成本計算：付款、收入、現金盤點，和原幣流出的轉帳（換回台幣、同幣別轉帳的轉出那邊）。
 * 收入（退稅、利息）依當下的換匯成本換算，換匯成本不因此改變。期初餘額和換入外幣的兌換台幣金額固定。
 */
export const isValued = (kind: string, orig: number) =>
  kind === "expense" || kind === "income" || kind === "cash_count" || (kind === "transfer" && orig < 0);

/** 換匯成本的 guard 一直被別的請求搶先（重試用完）：回 503，同步模組會稍後重送。 */
export const fxCostBusy = () => new ApiError(503, "FX_COST_BUSY", "同幣別的外幣帳戶剛好有別的變更，請稍後再試");

/** 帳戶分錄在重算裡的角色：台幣金額固定，或依換匯成本計算。 */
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

/** 分錄是不是記在這個幣別的外幣帳戶上。 */
const onCurrencyAccount = (row: PostingRow, currency: Currency) =>
  row.account_type === "asset" && row.account_currency === currency;

/**
 * 這個幣別的外幣帳戶上每筆沒刪除的交易（含全部分錄）、外幣帳戶那幾邊的分錄，以及指紋。
 * 放在同一個 batch 讀，指紋和分錄才是同一個時間點的。
 */
async function loadLegs(
  db: D1Database,
  currency: Currency,
): Promise<{ fingerprint: string; byTx: Map<string, PostingRow[]>; legs: FxLeg[] }> {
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
  const postings = rows.results as PostingRow[];
  return {
    fingerprint: (fp.results[0] as { fp: string }).fp,
    byTx: groupBy(postings, (p) => p.tx_id),
    legs: postings.filter((p) => onCurrencyAccount(p, currency)).map(legOf),
  };
}

/**
 * 寫入外幣帳戶的交易：legs 是這筆交易在這個幣別的外幣帳戶上的新樣子（同幣別的轉帳有兩邊），
 * 空的表示交易不再記在這個幣別的帳戶上（刪除、改帳戶）。
 */
export type FxChange = { txId: string; legs: FxLeg[] };

export type Revaluation = {
  /** 放在 batch 最前面。 */
  guard: D1PreparedStatement;
  /** 寫入的交易本身依換匯成本算出的金額；台幣金額固定或不再記在這個幣別的帳戶上時是 null。 */
  own: FxValue | null;
  /** 這個幣別裡其他要重算的交易：改分錄、月份彙總和稽核紀錄。 */
  statements: D1PreparedStatement[];
};

/**
 * 外幣帳戶有交易新增、修改或刪除時，同幣別所有外幣帳戶裡依換匯成本計算的交易全部依序重算，回傳要和那筆交易
 * 放在同一個 D1 batch 的語句。重算過金額變了的交易改分錄（小類那邊跟著改，分錄加總仍為 0）、更新月份彙總，
 * 並寫一列稽核紀錄，原因是「換匯成本重算」。每個帳戶切換日之前的舊交易不重算。
 */
export async function planRevaluation(
  db: D1Database,
  currency: Currency,
  change: FxChange | null,
  actor: AuditActor,
  now: string,
): Promise<Revaluation> {
  const { fingerprint, byTx, legs: loaded } = await loadLegs(db, currency);
  const legs = [...loaded.filter((l) => l.txId !== change?.txId), ...(change?.legs ?? [])];
  const openings = openingDates(legs);
  // 切換日之前的交易不算換匯成本，依換匯成本計算的交易記在那之前會算不出台幣金額。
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

  const statements: D1PreparedStatement[] = [];
  for (const e of entries) {
    if (e.fixed !== null || e.txId === change?.txId) continue;
    const value = result.values.get(e.txId);
    const postings = byTx.get(e.txId);
    if (!value || !postings) continue;
    const sides = postings.filter((p) => onCurrencyAccount(p, currency));
    // account 是外幣帳戶那一邊（同幣別的轉帳是轉入那邊），重算後的台幣金額是 value.amount；touched 是要改的分錄。
    let account: PostingRow | undefined;
    let touched: PostingRow[];
    let next: (p: PostingRow) => number;
    if (e.moved !== undefined) {
      // 同幣別的轉帳：轉入那邊 +台幣、轉出那邊 −同樣的台幣。
      account = sides.find((p) => (p.orig_amount ?? 0) > 0);
      if (!account || sides.length !== 2) continue;
      const to = account;
      touched = sides;
      next = (p) => (p.id === to.id ? value.amount : touched.includes(p) ? -value.amount : p.amount);
    } else {
      account = sides.find((p) => p.date >= (openings.get(p.account_id) ?? ""));
      if (!account) continue;
      const own = account;
      // 差額由不是付款帳戶的那個分錄（小類、未記錄的現金支出或匯兌損益）吸收；同幣別的轉帳只剩轉出那邊時
      // （轉入帳戶的切換日比轉帳晚），由轉入那邊吸收。
      const plug =
        postings.find((p) => p.account_type !== "asset") ?? sides.find((p) => p.id !== own.id);
      if (!plug) continue;
      const otherAssets = postings
        .filter((p) => p.account_type === "asset" && p.id !== own.id && p.id !== plug.id)
        .reduce((s, p) => s + p.amount, 0);
      const plugAmount = -(value.amount + otherAssets);
      touched = [own, plug];
      next = (p) => (p.id === own.id ? value.amount : p.id === plug.id ? plugAmount : p.amount);
    }
    const unchanged = touched.every((p) => next(p) === p.amount);
    if (unchanged && account.fx_rate === value.rate && account.is_estimate === Number(value.isEstimate)) continue;
    assertBalanced(postings.map((p) => ({ accountId: p.account_id, amount: next(p) })));
    const changed = touched.filter((p) => next(p) !== p.amount);
    statements.push(
      ...touched.map((p) =>
        db
          .prepare(
            `UPDATE postings SET amount = ?2,
                    fx_rate = CASE WHEN orig_currency IS NULL THEN fx_rate ELSE ?3 END,
                    is_estimate = CASE WHEN orig_currency IS NULL THEN is_estimate ELSE ?4 END
             WHERE id = ?1`,
          )
          .bind(p.id, next(p), value.rate, value.isEstimate ? 1 : 0),
      ),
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
    .bind(currency, fingerprint);
  const ownEntry = change && entries.find((e) => e.txId === change.txId);
  const own = ownEntry && ownEntry.fixed === null ? (result.values.get(ownEntry.txId) ?? null) : null;
  return { guard, own, statements };
}

/**
 * 外幣帳戶上還沒抓到市場匯率的估算（原幣餘額不夠、又抓不到匯率時先記 0）：整個幣別重算一次，
 * 那筆估算和之後依換匯成本計算的交易一起更新。稽核紀錄的操作者是系統。
 * 別的請求同時改了同幣別的帳戶時 guard 讓 batch 失敗，留到下次讀取再補。
 */
export async function fillPendingFxCosts(db: D1Database): Promise<void> {
  const { results } = await db
    .prepare(
      `SELECT DISTINCT a.currency
       FROM postings p
       JOIN transactions t ON t.id = p.tx_id
       JOIN accounts a ON a.id = p.account_id
       WHERE p.is_estimate = 1 AND p.fx_rate IS NULL AND t.deleted_at IS NULL
         AND a.type = 'asset' AND a.currency != 'TWD'`,
    )
    .all<{ currency: Currency }>();
  for (const { currency } of results) {
    const plan = await planRevaluation(db, currency, null, "system", new Date().toISOString());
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
 * 外幣帳戶在交易日之前，這個幣別的原幣餘額和換匯成本，記帳頁顯示「≈ NT$2,504・換匯成本」用。
 * 新的交易排在交易日當天最後；編輯時（txId）排在那筆交易原本的位置，也不算它自己。
 * 交易日早於這個帳戶的切換日時沒有換匯成本。
 */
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
  if (since && date < since) return { balance: 0, rate: null };
  const createdAt = (txId !== null && byTx.get(txId)?.[0]?.created_at) || new Date().toISOString();
  const probe: FxEntry = { txId: PROBE, date, createdAt, opening: false, orig: 0, fixed: 0 };
  // 只要探針之前的狀態，市場匯率不用真的查。
  const { before } = revalue([...entriesOf(legs.filter((l) => l.txId !== txId), openings), probe], () => null);
  return before.get(PROBE) ?? { balance: 0, rate: null };
}
