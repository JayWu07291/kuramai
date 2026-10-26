import { type AuditSnapshot, auditChanges, auditRow } from "./audit";
import { type Currency, HOME_CURRENCY } from "./currency";
import { fxCostBusy, type FxValue, isValued, planRevaluation } from "./fx-cost";
import type { PaymentMethod } from "./payment";
import { assertBalanced, type Posting } from "./postings";
import { addToMonthlySummary, removeFromMonthlySummary } from "./summary";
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
 * 這次的寫入。修改和刪除的 version 是寫入前讀到的版本：versionFrom 是 "client" 時是用戶端看到的版本，
 * 不符時回 409；"request" 時是同一個請求剛讀到的（期初餘額的 API 不帶版本），不符時重讀再寫。
 * 稽核快照的形狀由呼叫的地方決定（各自的 snapshotOf）。
 */
export type LedgerWrite = { txId: string; source: Source } & (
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
 * batch 的順序：version guard 和換匯成本的 guard 放最前面，彙總先扣掉原本的分錄再換掉分錄，換匯成本重算放最後。
 * dryRun 時不執行 batch，只回傳換匯成本算完之後的分錄。
 * 錯誤：已刪除回 404，用戶端的版本不符回 409（附上伺服器目前的交易），換匯成本的 guard 重試用完回 503。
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
      if (write.op !== "create") {
        const row = await db
          .prepare("SELECT version, deleted_at FROM transactions WHERE id = ?")
          .bind(write.txId)
          .first<{ version: number; deleted_at: string | null }>();
        if (!row || row.deleted_at !== null) throw notFound();
        const fromClient = write.op === "delete" || write.versionFrom === "client";
        if (row.version !== write.version && fromClient) throw await conflict(db, write.txId);
      }
      if (attempt >= FX_RETRIES) throw fxCostBusy();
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
    const plan = await planRevaluation(db, currency, { txId: write.txId, legs }, write.source, now);
    guards.push(plan.guard);
    revaluations.push(...plan.statements);
    if (sides.length > 0 && plan.own) applyValue(postings, sides, plan.own);
  }
  return { guards, revaluations };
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
export function guardVersion(db: D1Database, id: string, version: number): D1PreparedStatement {
  return db
    .prepare(
      `SELECT CASE WHEN version = ?2 AND deleted_at IS NULL THEN 1 ELSE json(id) END
       FROM transactions WHERE id = ?1`,
    )
    .bind(id, version);
}

/** guardVersion 或換匯成本重算的 guard（planRevaluation）讓 batch 失敗。 */
export const isGuardFailure = (err: unknown) => err instanceof Error && err.message.includes("malformed JSON");

/** 換匯成本重算的 guard 失敗（同一個外幣帳戶剛被別的請求改過）時，重讀再寫的次數上限。 */
export const FX_RETRIES = 3;

/**
 * guard 讓 batch 失敗後決定怎麼辦：交易已刪除或版本不符時回報 404 或 409；版本沒變表示是換匯成本重算的
 * guard 擋下的，次數還沒用完就回傳 null，讓呼叫的地方重讀再寫。
 */
export async function afterGuardFailure(
  db: D1Database,
  id: string,
  version: number,
  err: unknown,
  attempt: number,
): Promise<unknown> {
  if (!isGuardFailure(err)) return err;
  const current = await getTransaction(db, id);
  if (!current) return notFound();
  if (current.version !== version) return new VersionConflict(current);
  return attempt < FX_RETRIES ? null : fxCostBusy();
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
