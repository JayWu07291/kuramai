import type { AuditActor, AuditReason, AuditSnapshot } from "./audit";
import { type Currency, HOME_CURRENCY } from "./currency";
import { ApiError } from "./errors";
import { fxCostBusy, type FxValue, isValued, planRevaluation, type Revalued } from "./fx-cost";
import type { PaymentMethod } from "./payment";
import { assertBalanced, type Encoded, type Posting } from "./postings";
import { OPENING_BALANCE_KIND, type Source } from "./transaction-kinds";
import { type ForeignAmount, getTransaction, notFound, VersionConflict } from "./transaction-read";

// 動到分錄的寫入都經過這裡：guard、交易表頭、分錄、標籤、月份彙總、稽核紀錄和換匯成本重算放在同一個 D1 batch，
// 順序規則只寫在 writeLedger 裡（CODING_STANDARDS「動到分錄的寫入」）。

/**
 * 要寫入的分錄：外幣交易的分錄另外記原幣金額和匯率，匯率是 null 時台幣金額先記 0，之後補算。
 * fxLeg 是記在外幣帳戶上的那一邊（同幣別外幣帳戶之間的轉帳兩邊都是），跟著換匯成本重算；
 * plug 是依換匯成本計算時吸收差額的那一個（小類、未記錄的現金支出或匯兌損益），金額由外幣腳決定。
 */
export type LedgerPosting = Posting & { foreign: ForeignAmount | null; isEstimate: boolean; fxLeg?: boolean; plug?: boolean };

/** codec 編好的分錄，把角色標成 fxLeg 和 plug。 */
export const flagged = ({ postings, roles }: Encoded): LedgerPosting[] =>
  postings.map((p, i) => ({ ...p, fxLeg: roles[i].fxLeg, plug: roles[i].plug }));

/** 交易表頭。tagIds 是 undefined 時不動標籤（現金盤點、期初餘額沒有標籤）。 */
export type LedgerHeader = {
  kind: string;
  date: string;
  item: string;
  note: string | null;
  paymentMethod: PaymentMethod | null;
  /** 現金盤點的實際金額；其他交易是 null。 */
  actualAmount: number | null;
  tagIds?: number[];
};

/** 寫入後的稽核快照；要用到換匯成本算出的金額時（外幣現金盤點的台幣差額），傳一個收到算完的分錄的函式。 */
type AfterSnapshot = AuditSnapshot | ((postings: LedgerPosting[]) => AuditSnapshot);

/**
 * 台幣現金盤點算差額時讀到的帳上餘額：accountId 在 until（盤點日）當天結束時的餘額，不算這次寫入的交易自己。
 * 讀完到寫入之間同帳戶記了交易日在 until 之前的交易，差額就算錯了，guard 讓 batch 失敗、重讀再寫。
 * 外幣現金帳戶不用：換匯成本重算的 guard 已經擋住同幣別帳戶的任何變更。
 */
export type BookBalance = { accountId: number; until: string; amount: number };

/**
 * 這次的寫入。修改和刪除的 version 是寫入前讀到的版本：versionFrom 是 "client" 時是用戶端看到的版本，
 * 不符時回 409；"request" 時是同一個請求剛讀到的（期初餘額的 API 不帶版本），不符時重讀再寫。
 * 稽核快照的形狀由呼叫的地方決定（各自的 snapshotOf）。
 */
export type LedgerWrite = { txId: string; source: Source; bookBalance?: BookBalance } & (
  | { op: "create"; header: LedgerHeader; postings: LedgerPosting[]; after: AfterSnapshot }
  | {
      op: "update";
      version: number;
      versionFrom: "client" | "request";
      header: LedgerHeader;
      postings: LedgerPosting[];
      before: AuditSnapshot;
      after: AfterSnapshot;
    }
  | { op: "delete"; version: number }
);

/** 寫入（或 dryRun 時算出）的分錄，填好了換匯成本；now 是 updated_at。新增時 id 已存在是 "exists"。 */
export type LedgerResult = { postings: LedgerPosting[]; now: string } | "exists";

const isDuplicateId = (err: unknown) =>
  err instanceof Error && err.message.includes("UNIQUE constraint failed: transactions.id");

/**
 * 寫入一筆交易。plan 依目前的 D1 狀態產生這次的寫入；guard 讓 batch 失敗要重試時會再呼叫一次，讓它重讀資料。
 * batch 的順序：version guard、帳上餘額的 guard 和換匯成本的 guard 放最前面，彙總先扣掉原本的分錄再換掉分錄，換匯成本重算放最後。
 * dryRun 時不執行 batch，只回傳換匯成本算完之後的分錄。
 * 錯誤：已刪除回 404，用戶端的版本不符回 409（附上伺服器目前的交易），guard 重試用完回 503，錯誤碼依失敗的原因（busyError）。
 */
export async function writeLedger(
  db: D1Database,
  plan: () => Promise<LedgerWrite>,
  { dryRun = false }: { dryRun?: boolean } = {},
): Promise<LedgerResult> {
  for (let attempt = 1; ; attempt++) {
    const write = await plan();
    const now = new Date().toISOString();
    const current = write.op === "create" ? null : await loadCurrent(db, write.txId);
    const postings = write.op === "delete" ? [] : write.postings;
    const fx = await revalue(db, write, postings, current, now);
    if (write.op !== "delete") assertBalanced(postings);
    if (dryRun) return { postings, now };
    try {
      await db.batch([
        ...(write.op === "create" ? [] : [guardVersion(db, write.txId, write.version)]),
        ...(write.bookBalance ? [guardBookBalance(db, write.txId, write.bookBalance)] : []),
        ...fx.guards,
        ...(write.op === "create" ? [] : [removeFromMonthlySummary(db, write.txId)]),
        ...headerStatements(db, write, now),
        ...insertPostings(db, write.txId, postings),
        ...(write.op === "delete" ? [] : addToMonthlySummary(db, write.header.date, postings)),
        ...auditStatements(db, write, postings, now),
        ...fx.revaluations,
      ]);
      return { postings, now };
    } catch (err) {
      // 兩個重送同時抵達時，後到的那個撞上主鍵。
      if (write.op === "create" && isDuplicateId(err)) return "exists";
      if (!isGuardFailure(err)) throw err;
      let versionMoved = false;
      if (write.op !== "create") {
        const row = await db
          .prepare("SELECT version, deleted_at FROM transactions WHERE id = ?")
          .bind(write.txId)
          .first<{ version: number; deleted_at: string | null }>();
        if (!row || row.deleted_at !== null) throw notFound();
        versionMoved = row.version !== write.version;
        const fromClient = write.op === "delete" || write.versionFrom === "client";
        if (versionMoved && fromClient) throw await conflict(db, write.txId);
      }
      if (attempt >= GUARD_RETRIES) throw await busyError(db, write, versionMoved, fx.guards.length > 0);
    }
  }
}

async function conflict(db: D1Database, id: string): Promise<Error> {
  const current = await getTransaction(db, id);
  return current ? new VersionConflict(current) : notFound();
}

/** 修改、刪除前的那筆交易：建立時間決定它在換匯成本重算裡的順序，原本記在哪些外幣上也要重算。 */
type Current = { createdAt: string; currencies: Currency[] };

async function loadCurrent(db: D1Database, txId: string): Promise<Current> {
  const { results } = await db
    .prepare(
      `SELECT t.created_at, a.currency
       FROM transactions t
       LEFT JOIN postings p ON p.tx_id = t.id
       LEFT JOIN accounts a ON a.id = p.account_id AND a.type = 'asset' AND a.currency != '${HOME_CURRENCY}'
       WHERE t.id = ?`,
    )
    .bind(txId)
    .all<{ created_at: string; currency: Currency | null }>();
  if (results.length === 0) throw notFound();
  return {
    createdAt: results[0].created_at,
    currencies: results.flatMap((r) => (r.currency === null ? [] : [r.currency])),
  };
}

function headerStatements(db: D1Database, write: LedgerWrite, now: string): D1PreparedStatement[] {
  const { txId } = write;
  if (write.op === "delete") {
    return [
      db
        .prepare("UPDATE transactions SET deleted_at = ?1, version = version + 1, updated_at = ?1 WHERE id = ?2 AND version = ?3")
        .bind(now, txId, write.version),
    ];
  }
  const h = write.header;
  if (write.op === "create") {
    return [
      db
        .prepare(
          `INSERT INTO transactions (id, kind, date, item, note, payment_method, actual_amount, source, created_at, updated_at)
           VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
        )
        .bind(txId, h.kind, h.date, h.item, h.note, h.paymentMethod, h.actualAmount, write.source, now, now),
      ...insertTags(db, txId, h.tagIds ?? []),
    ];
  }
  return [
    db
      .prepare(
        `UPDATE transactions
         SET kind = ?, date = ?, item = ?, note = ?, payment_method = ?, actual_amount = ?, version = version + 1, updated_at = ?
         WHERE id = ? AND version = ?`,
      )
      .bind(h.kind, h.date, h.item, h.note, h.paymentMethod, h.actualAmount, now, txId, write.version),
    db.prepare("DELETE FROM postings WHERE tx_id = ?").bind(txId),
    ...(h.tagIds === undefined
      ? []
      : [db.prepare("DELETE FROM transaction_tags WHERE tx_id = ?").bind(txId), ...insertTags(db, txId, h.tagIds)]),
  ];
}

const insertTags = (db: D1Database, id: string, tagIds: number[]) =>
  tagIds.map((tagId) => db.prepare("INSERT INTO transaction_tags (tx_id, tag_id) VALUES (?, ?)").bind(id, tagId));

const insertPostings = (db: D1Database, id: string, postings: LedgerPosting[]) =>
  postings.map((p) =>
    db
      .prepare(
        `INSERT INTO postings (tx_id, account_id, amount, orig_currency, orig_amount, fx_rate, is_estimate)
         VALUES (?, ?, ?, ?, ?, ?, ?)`,
      )
      .bind(id, p.accountId, p.amount, p.foreign?.currency ?? null, p.foreign?.amount ?? null, p.foreign?.rate ?? null, p.isEstimate ? 1 : 0),
  );

function auditStatements(db: D1Database, write: LedgerWrite, postings: LedgerPosting[], now: string): D1PreparedStatement[] {
  if (write.op === "delete") return [auditRow(db, write.txId, "deletedAt", null, JSON.stringify(now), "刪除", write.source, now)];
  const after = typeof write.after === "function" ? write.after(postings) : write.after;
  if (write.op === "create") return auditChanges(db, write.txId, null, after, "新增", write.source, now);
  return auditChanges(db, write.txId, write.before, after, "修改", write.source, now);
}

/**
 * 這筆交易記到或原本記在的外幣，每個幣別都重算換匯成本（fx-cost.ts）。這筆交易本身依換匯成本計算時，
 * 算出的金額依 plug 規則直接填進 postings。
 */
async function revalue(
  db: D1Database,
  write: LedgerWrite,
  postings: LedgerPosting[],
  current: Current | null,
  now: string,
): Promise<{ guards: D1PreparedStatement[]; revaluations: D1PreparedStatement[] }> {
  const legCurrency = (p: LedgerPosting) => (p.fxLeg ? (p.foreign?.currency ?? null) : null);
  const currencies = new Set([
    ...postings.flatMap((p) => legCurrency(p) ?? []),
    ...(current?.currencies ?? []),
  ]);
  // 刪除時沒有新的分錄，legs 是空的。
  const header = write.op === "delete" ? null : write.header;
  const guards: D1PreparedStatement[] = [];
  const revaluations: D1PreparedStatement[] = [];
  for (const currency of currencies) {
    const sides = postings.filter((p) => legCurrency(p) === currency);
    const legs = header
      ? sides.map((p) => {
          const orig = p.foreign?.amount ?? 0;
          return {
            txId: write.txId,
            accountId: p.accountId,
            date: header.date,
            createdAt: current?.createdAt ?? now,
            opening: header.kind === OPENING_BALANCE_KIND,
            orig,
            fixed: isValued(header.kind, orig) ? null : p.amount,
          };
        })
      : [];
    const plan = await planRevaluation(db, currency, { txId: write.txId, legs });
    guards.push(plan.guard);
    revaluations.push(...revaluationStatements(db, plan.revalued, write.source, now));
    if (sides.length > 0 && plan.own) applyValue(postings, sides, plan.own);
  }
  return { guards, revaluations };
}

/** 換匯成本重算過的交易：改分錄（外幣分錄連匯率和估算標記）、月份彙總加上差額、稽核紀錄記「換匯成本重算」。 */
function revaluationStatements(db: D1Database, revalued: Revalued[], actor: AuditActor, now: string): D1PreparedStatement[] {
  return revalued.flatMap((r) => [
    ...r.postings.map((p) =>
      db
        .prepare(
          `UPDATE postings SET amount = ?2,
                  fx_rate = CASE WHEN orig_currency IS NULL THEN fx_rate ELSE ?3 END,
                  is_estimate = CASE WHEN orig_currency IS NULL THEN is_estimate ELSE ?4 END
           WHERE id = ?1`,
        )
        .bind(p.id, p.amount, r.rate, r.isEstimate ? 1 : 0),
    ),
    ...addToMonthlySummary(
      db,
      r.date,
      r.postings.filter((p) => p.amount !== p.previous).map((p) => ({ accountId: p.accountId, amount: p.amount - p.previous })),
    ),
    ...r.audit.map((a) => auditRow(db, r.txId, a.field, a.oldValue, a.newValue, "換匯成本重算", actor, now)),
  ]);
}

/**
 * plug 規則：把依換匯成本算出的金額填進外幣腳，吸收差額的分錄跟著改，分錄加總仍為 0。
 * 同幣別外幣帳戶之間的轉帳（sides 有兩邊）沒有吸收差額的分錄：轉入那邊 +台幣、轉出那邊 −同樣的台幣。
 */
function applyValue(postings: LedgerPosting[], sides: LedgerPosting[], value: FxValue): void {
  if (sides.length > 1) {
    for (const p of sides) {
      p.amount = Math.sign(p.foreign?.amount ?? 0) * value.amount;
      p.isEstimate = value.isEstimate;
      if (p.foreign) p.foreign.rate = value.rate;
    }
    return;
  }
  const [account] = sides;
  account.amount = value.amount;
  account.isEstimate = value.isEstimate;
  if (account.foreign) account.foreign.rate = value.rate;
  const plug = postings.find((p) => p.plug);
  if (!plug) throw new Error("依換匯成本計算的交易沒有吸收差額的分錄");
  plug.amount = -postings.filter((p) => p !== plug).reduce((s, p) => s + p.amount, 0);
  if (plug.foreign) {
    plug.foreign.rate = value.rate;
    plug.isEstimate = value.isEstimate;
  }
}

/**
 * 修改和刪除的 batch 的第一個語句：version 不符或已刪除時讓整個 batch 失敗並回滾，
 * 擋住讀完版本到寫入之間被別的請求改掉的情況。SQLite 只能在 trigger 裡 RAISE，
 * 所以用 json() 解析 UUID 失敗來中止；參數取自那一列，SQLite 不會提前算。
 */
function guardVersion(db: D1Database, id: string, version: number): D1PreparedStatement {
  return db
    .prepare(
      `SELECT CASE WHEN version = ?2 AND deleted_at IS NULL THEN 1 ELSE json(id) END
       FROM transactions WHERE id = ?1`,
    )
    .bind(id, version);
}

/**
 * 每個付款帳戶的期初餘額交易：期初餘額記在付款帳戶那一邊的分錄上。帳戶頁的餘額（payment-accounts.ts 的 queryBalances）
 * 和 guardBookBalance 共用，兩邊算出的帳上餘額才一致。
 */
export const OPENING_BALANCES = `
  SELECT t.date, p.account_id, p.amount, p.orig_amount
  FROM transactions t
  JOIN postings p ON p.tx_id = t.id
  JOIN accounts a ON a.id = p.account_id AND a.type = 'asset'
  WHERE t.kind = '${OPENING_BALANCE_KIND}' AND t.deleted_at IS NULL`;

/**
 * 帳上餘額的 guard：用和 queryBalances 一樣的規則重算這個帳戶在 until 的餘額（切換日當天和之後、until 當天和之前、
 * 沒刪除的分錄，不算 txId 自己），和讀到的不符時用 json() 中止，同 guardVersion。
 * 新增時 txId 還不存在，排除它沒有影響；修改盤點時排除的就是這筆盤點自己，和算差額時的帳上餘額一致。
 * 只比加總而不逐筆比對（CODING_STANDARDS「D1 寫入」）：寫入用到的值就是這個加總，差額只由它決定，
 * 加總沒變時就算分錄換過，算出的差額也還是對的。
 */
function guardBookBalance(db: D1Database, txId: string, { accountId, until, amount }: BookBalance): D1PreparedStatement {
  return db
    .prepare(
      `WITH opening AS (${OPENING_BALANCES})
       SELECT CASE WHEN COALESCE(SUM(p.amount), 0) = ?4 THEN 1 ELSE json('book balance ' || COALESCE(SUM(p.amount), 0)) END
       FROM postings p
       JOIN transactions t ON t.id = p.tx_id
       LEFT JOIN opening o ON o.account_id = p.account_id
       WHERE p.account_id = ?1 AND t.deleted_at IS NULL AND (o.date IS NULL OR t.date >= o.date) AND t.date <= ?2
         AND t.id != ?3`,
    )
    .bind(accountId, until, txId, amount);
}

/** guardVersion、guardBookBalance 或換匯成本重算的 guard（planRevaluation）讓 batch 失敗。 */
const isGuardFailure = (err: unknown) => err instanceof Error && err.message.includes("malformed JSON");

/** guard 失敗（讀完到寫入之間被別的請求搶先）時，重讀再寫的次數上限。 */
const GUARD_RETRIES = 3;

/** 不帶版本的修改（期初餘額）每次讀到的版本都剛好被別的請求改掉。 */
const transactionBusy = () => new ApiError(503, "TRANSACTION_BUSY", "這筆交易剛好有別的變更，請稍後再試");

/** 台幣現金盤點每次讀完帳上餘額，都剛好有別的交易記進這個帳戶。 */
const bookBalanceBusy = () => new ApiError(503, "BOOK_BALANCE_BUSY", "這個現金帳戶的帳上餘額剛好有別的變更，請稍後再試");

/**
 * 重試用完時回的 503，依最後一次 guard 失敗的原因：版本被改掉、帳上餘額變了（單獨再跑一次 guard 確認），
 * 都不是時是換匯成本的 guard。同步模組收到 503 會稍後重送。
 */
async function busyError(db: D1Database, write: LedgerWrite, versionMoved: boolean, revalued: boolean): Promise<ApiError> {
  if (versionMoved) return transactionBusy();
  if (write.bookBalance) {
    try {
      await guardBookBalance(db, write.txId, write.bookBalance).first();
    } catch (err) {
      if (!isGuardFailure(err)) throw err;
      return bookBalanceBusy();
    }
  }
  return revalued ? fxCostBusy() : transactionBusy();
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
    const plan = await planRevaluation(db, currency, null);
    if (plan.revalued.length === 0) continue;
    try {
      await db.batch([plan.guard, ...revaluationStatements(db, plan.revalued, "system", new Date().toISOString())]);
    } catch (err) {
      if (!isGuardFailure(err)) throw err;
    }
  }
}

/**
 * fillPendingEstimates 補算一個分錄時的彙總：stillPending（SQL 條件，p 是分錄、t 是交易，?1 是分錄 id）成立時，
 * 把補上的金額計入那筆交易交易日所屬的月份。要和填金額的語句放在同一個 batch、排在它前面，兩句用同一個條件，
 * 同時有兩個請求在補算也不會重複計入。
 */
export function addFilledEstimateToSummary(
  db: D1Database,
  stillPending: string,
  postingId: number,
  amount: number,
): D1PreparedStatement {
  return db
    .prepare(
      `INSERT INTO monthly_summary (month, account_id, amount)
       SELECT substr(t.date, 1, 7), p.account_id, ?2
       FROM postings p JOIN transactions t ON t.id = p.tx_id
       WHERE ${stillPending}
       ON CONFLICT (month, account_id) DO UPDATE SET amount = amount + excluded.amount`,
    )
    .bind(postingId, amount);
}

/**
 * 把一筆交易的分錄計入交易日所屬月份的彙總。回傳的語句要和寫入交易的語句放在同一個 D1 batch，
 * 交易寫入失敗時彙總也不會被改到。
 */
function addToMonthlySummary(db: D1Database, date: string, postings: Posting[]): D1PreparedStatement[] {
  const month = date.slice(0, 7);
  return postings.map((p) =>
    db
      .prepare(
        `INSERT INTO monthly_summary (month, account_id, amount) VALUES (?, ?, ?)
         ON CONFLICT (month, account_id) DO UPDATE SET amount = amount + excluded.amount`,
      )
      .bind(month, p.accountId, p.amount),
  );
}

/**
 * 把一筆交易目前存在 D1 的分錄從彙總扣掉（修改前、刪除時），規則和 addToMonthlySummary 一樣。
 * 分錄和交易日在同一個 batch 裡讀，所以讀完交易到寫入之間補算（fillPendingEstimates）改過的金額也扣得到，
 * 不會重複計入。要放在改交易日、刪掉或換掉分錄的語句前面。
 */
function removeFromMonthlySummary(db: D1Database, txId: string): D1PreparedStatement {
  return db
    .prepare(
      `INSERT INTO monthly_summary (month, account_id, amount)
       SELECT substr(t.date, 1, 7), p.account_id, -p.amount
       FROM postings p JOIN transactions t ON t.id = p.tx_id
       WHERE p.tx_id = ?1
       ON CONFLICT (month, account_id) DO UPDATE SET amount = amount + excluded.amount`,
    )
    .bind(txId);
}

/**
 * 寫入稽核紀錄的語句：before 和 after 不同的欄位各一列，新增時 before 是 null。
 * 要和寫入交易的語句放在同一個 D1 batch。
 */
function auditChanges(
  db: D1Database,
  txId: string,
  before: AuditSnapshot | null,
  after: AuditSnapshot,
  reason: AuditReason,
  actor: AuditActor,
  at: string,
): D1PreparedStatement[] {
  // 只有一邊有的欄位（例如改成或改掉電子支付付外幣的實際台幣金額），另一邊當作 null。
  const fields = new Set([...Object.keys(before ?? {}), ...Object.keys(after)]);
  return [...fields]
    .map((field) => [field, before && JSON.stringify(before[field] ?? null), JSON.stringify(after[field] ?? null)] as const)
    .filter(([, oldValue, newValue]) => oldValue !== newValue)
    .map(([field, oldValue, newValue]) => auditRow(db, txId, field, oldValue, newValue, reason, actor, at));
}

function auditRow(
  db: D1Database,
  txId: string,
  field: string,
  oldValue: string | null,
  newValue: string | null,
  reason: AuditReason,
  actor: AuditActor,
  at: string,
): D1PreparedStatement {
  return db
    .prepare(
      `INSERT INTO audit_log (tx_id, field, old_value, new_value, reason, actor, created_at)
       VALUES (?, ?, ?, ?, ?, ?, ?)`,
    )
    .bind(txId, field, oldValue, newValue, reason, actor, at);
}
