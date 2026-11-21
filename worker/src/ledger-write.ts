import type { AuditActor, AuditReason, AuditSnapshot } from "./audit";
import type { Currency } from "./currency";
import { ApiError } from "./errors";
import { fxCostBusy, isValued, planRevaluation, type Revalued } from "./fx-cost";
import type { PaymentMethod } from "./payment";
import {
  applyFxCost, assertBalanced, decode, type Encoded, type LedgerPosting, type Posting, type PostingRow, snapshotOf, storedEntry,
} from "./postings";
import { OPENING_BALANCE_KIND, type Source } from "./transaction-kinds";
import { getTransaction, notFound, VersionConflict } from "./transaction-read";

export type LedgerHeader = {
  kind: string;
  date: string;
  item: string;
  note: string | null;
  paymentMethod: PaymentMethod | null;
  actualAmount: number | null;
  tagIds?: number[];
};

export type BookBalance = { accountId: number; until: string; amount: number };

export type LedgerWrite = { txId: string; source: Source; bookBalance?: BookBalance } & (
  | { op: "create"; header: LedgerHeader; entry: Encoded }
  | { op: "update"; version: number; versionFrom: "client" | "request"; header: LedgerHeader; entry: Encoded }
  | { op: "delete"; version: number }
);

export type LedgerPlan = { write: LedgerWrite | null; context: unknown };

export type LedgerResult<P extends LedgerPlan> = P extends { write: infer W; context: infer C }
  ? W extends null
    ? { outcome: "skipped"; context: C }
    : { outcome: "written"; postings: LedgerPosting[]; now: string; context: C } | (W extends { op: "create" } ? { outcome: "exists" } : never)
  : never;

type AnyLedgerResult =
  | { outcome: "written"; postings: LedgerPosting[]; now: string; context: unknown }
  | { outcome: "skipped"; context: unknown }
  | { outcome: "exists" };

const isDuplicateId = (err: unknown) =>
  err instanceof Error && err.message.includes("UNIQUE constraint failed: transactions.id");

export async function writeLedger<P extends LedgerPlan>(
  db: D1Database,
  plan: () => Promise<P>,
  options?: { dryRun?: boolean },
): Promise<LedgerResult<P>>;
export async function writeLedger(
  db: D1Database,
  plan: () => Promise<LedgerPlan>,
  { dryRun = false }: { dryRun?: boolean } = {},
): Promise<AnyLedgerResult> {
  for (let attempt = 1; ; attempt++) {
    const { write, context } = await plan();
    if (!write) return { outcome: "skipped", context };
    const now = new Date().toISOString();
    const steps = stepsOf(db, write, now);
    const { replaces, next } = steps;
    const current = replaces ? await loadCurrent(db, write.txId) : null;
    const fx = await revalue(db, write, next, current, now);
    const { postings } = fx;
    if (next) assertBalanced(postings);
    if (dryRun) return { outcome: "written", postings, now, context };
    try {
      await db.batch([
        ...(replaces ? [guardVersion(db, write.txId, replaces.version)] : []),
        ...(write.bookBalance ? [guardBookBalance(db, write.txId, write.bookBalance)] : []),
        ...fx.guards,
        ...(replaces ? [removeFromMonthlySummary(db, write.txId)] : []),
        ...steps.header,
        ...insertPostings(db, write.txId, postings),
        ...(next ? addToMonthlySummary(db, next.header.date, postings) : []),
        ...steps.audit(postings, current),
        ...fx.revaluations,
      ]);
      return { outcome: "written", postings, now, context };
    } catch (err) {
      if (!replaces && isDuplicateId(err)) return { outcome: "exists" };
      if (!isGuardFailure(err)) throw err;
      let versionMoved = false;
      if (replaces) {
        const row = await db
          .prepare("SELECT version, deleted_at FROM transactions WHERE id = ?")
          .bind(write.txId)
          .first<{ version: number; deleted_at: string | null }>();
        if (!row || row.deleted_at !== null) throw notFound();
        versionMoved = row.version !== replaces.version;
        if (versionMoved && replaces.fromClient) throw await conflict(db, write.txId);
      }
      if (attempt >= GUARD_RETRIES) throw await busyError(db, write, versionMoved, fx.guards.length > 0);
    }
  }
}

async function conflict(db: D1Database, id: string): Promise<Error> {
  const current = await getTransaction(db, id);
  return current ? new VersionConflict(current) : notFound();
}

type Current = { createdAt: string; currencies: Currency[]; snapshot: () => AuditSnapshot };

type CurrentRow = PostingRow & {
  kind: string;
  date: string;
  item: string;
  note: string | null;
  payment_method: PaymentMethod | null;
  actual_amount: number | null;
  created_at: string;
};

async function loadCurrent(db: D1Database, txId: string): Promise<Current> {
  const [rows, tags] = await Promise.all([
    db
      .prepare(
        `SELECT t.kind, t.date, t.item, t.note, t.payment_method, t.actual_amount, t.created_at,
                p.account_id, p.amount, p.orig_currency, p.orig_amount, p.fx_rate, p.is_estimate,
                a.type AS account_type, a.currency AS account_currency
         FROM transactions t
         JOIN postings p ON p.tx_id = t.id
         JOIN accounts a ON a.id = p.account_id
         WHERE t.id = ?
         ORDER BY p.id`,
      )
      .bind(txId)
      .all<CurrentRow>(),
    db.prepare("SELECT tag_id FROM transaction_tags WHERE tx_id = ?").bind(txId).all<{ tag_id: number }>(),
  ]);
  const { results } = rows;
  if (results.length === 0) throw notFound();
  const [t] = results;
  const entry = storedEntry(t.kind, results);
  const { postings } = entry;
  const header = {
    kind: t.kind,
    date: t.date,
    item: t.item,
    note: t.note,
    paymentMethod: t.payment_method,
    actualAmount: t.actual_amount,
    tagIds: tags.results.map((r) => r.tag_id),
  };
  return {
    createdAt: t.created_at,
    currencies: postings.flatMap((p, i) => (entry.roles[i].fxLeg && p.foreign ? [p.foreign.currency] : [])),
    snapshot: () => snapshotOf(header, decode(header, entry)),
  };
}

type Next = { header: LedgerHeader; entry: Encoded };

type Steps = {
  replaces: { version: number; fromClient: boolean } | null;
  next: Next | null;
  header: D1PreparedStatement[];
  audit: (postings: LedgerPosting[], current: Current | null) => D1PreparedStatement[];
};

function stepsOf(db: D1Database, write: LedgerWrite, now: string): Steps {
  const { txId, source } = write;
  const after = ({ header, entry }: Next, postings: LedgerPosting[]) =>
    snapshotOf(header, decode(header, { postings, roles: entry.roles }));
  switch (write.op) {
    case "create": {
      const { header: h } = write;
      return {
        replaces: null,
        next: write,
        header: [
          db
            .prepare(
              `INSERT INTO transactions (id, kind, date, item, note, payment_method, actual_amount, source, created_at, updated_at)
               VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
            )
            .bind(txId, h.kind, h.date, h.item, h.note, h.paymentMethod, h.actualAmount, source, now, now),
          ...insertTags(db, txId, h.tagIds ?? []),
        ],
        audit: (postings) => auditChanges(db, txId, null, after(write, postings), "新增", source, now),
      };
    }
    case "update": {
      const { header: h } = write;
      return {
        replaces: { version: write.version, fromClient: write.versionFrom === "client" },
        next: write,
        header: [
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
        ],
        audit: (postings, current) => {
          if (!current) throw new Error(`修改交易 ${txId} 時沒有讀到修改前的樣子`);
          return auditChanges(db, txId, current.snapshot(), after(write, postings), "修改", source, now);
        },
      };
    }
    case "delete":
      return {
        replaces: { version: write.version, fromClient: true },
        next: null,
        header: [
          db
            .prepare("UPDATE transactions SET deleted_at = ?1, version = version + 1, updated_at = ?1 WHERE id = ?2 AND version = ?3")
            .bind(now, txId, write.version),
        ],
        audit: () => [auditRow(db, txId, "deletedAt", null, JSON.stringify(now), "刪除", source, now)],
      };
  }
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

async function revalue(
  db: D1Database,
  write: LedgerWrite,
  next: Next | null,
  current: Current | null,
  now: string,
): Promise<{ postings: LedgerPosting[]; guards: D1PreparedStatement[]; revaluations: D1PreparedStatement[] }> {
  const entry: Encoded = next?.entry ?? { postings: [], roles: [] };
  const fxLegs = entry.postings.filter((_, i) => entry.roles[i].fxLeg);
  const currencies = new Set([
    ...fxLegs.flatMap((p) => p.foreign?.currency ?? []),
    ...(current?.currencies ?? []),
  ]);
  const header = next?.header ?? null;
  let postings = entry.postings;
  const guards: D1PreparedStatement[] = [];
  const revaluations: D1PreparedStatement[] = [];
  for (const currency of currencies) {
    const sides = fxLegs.filter((p) => p.foreign?.currency === currency);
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
    if (sides.length > 0 && plan.own) postings = applyFxCost({ postings, roles: entry.roles }, plan.own);
  }
  return { postings, guards, revaluations };
}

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

function guardVersion(db: D1Database, id: string, version: number): D1PreparedStatement {
  return db
    .prepare(
      `SELECT CASE WHEN version = ?2 AND deleted_at IS NULL THEN 1 ELSE json(id) END
       FROM transactions WHERE id = ?1`,
    )
    .bind(id, version);
}

export const OPENING_BALANCES = `
  SELECT t.date, p.account_id, p.amount, p.orig_amount
  FROM transactions t
  JOIN postings p ON p.tx_id = t.id
  JOIN accounts a ON a.id = p.account_id AND a.type = 'asset'
  WHERE t.kind = '${OPENING_BALANCE_KIND}' AND t.deleted_at IS NULL`;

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

const isGuardFailure = (err: unknown) => err instanceof Error && err.message.includes("malformed JSON");

const GUARD_RETRIES = 3;

const transactionBusy = () => new ApiError(503, "TRANSACTION_BUSY", "這筆交易剛好有別的變更，請稍後再試");

const bookBalanceBusy = () => new ApiError(503, "BOOK_BALANCE_BUSY", "這個現金帳戶的帳上餘額剛好有別的變更，請稍後再試");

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

const STILL_PENDING = "p.id = ?1 AND p.fx_rate IS NULL AND t.deleted_at IS NULL";

export function fillEstimate(db: D1Database, postingId: number, amount: number, rate: number): D1PreparedStatement[] {
  return [
    db
      .prepare(
        `INSERT INTO monthly_summary (month, account_id, amount)
         SELECT substr(t.date, 1, 7), p.account_id, ?2
         FROM postings p JOIN transactions t ON t.id = p.tx_id
         WHERE ${STILL_PENDING}
         ON CONFLICT (month, account_id) DO UPDATE SET amount = amount + excluded.amount`,
      )
      .bind(postingId, amount),
    db
      .prepare(
        `UPDATE postings SET amount = ?2, fx_rate = ?3
         WHERE id IN (SELECT p.id FROM postings p JOIN transactions t ON t.id = p.tx_id WHERE ${STILL_PENDING})`,
      )
      .bind(postingId, amount, rate),
  ];
}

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

function auditChanges(
  db: D1Database,
  txId: string,
  before: AuditSnapshot | null,
  after: AuditSnapshot,
  reason: AuditReason,
  actor: AuditActor,
  at: string,
): D1PreparedStatement[] {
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
