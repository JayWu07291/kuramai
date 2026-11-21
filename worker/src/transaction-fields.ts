import { HOME_CURRENCY } from "./currency";
import { validationError } from "./errors";
import type { CategoryKind } from "./transaction-kinds";
import type { CategorizedTransaction, EntryTransaction, TransferTransaction } from "./transaction-read";
import type { NewCategorized, NewTransfer, TransactionFields } from "./transactions";

export type Fields = Omit<NewCategorized, "id" | "source"> | Omit<NewTransfer, "id" | "source">;

type Common = Pick<Fields, "date" | "item" | "note" | "amount" | "tagIds">;

const TRANSFER_HAS_NO_CATEGORY = "轉帳沒有小類、付款帳戶、付款方式和實際台幣金額，請改用轉出和轉入帳戶";
const CATEGORIZED_HAS_NO_TRANSFER = "支出和收入沒有轉出、轉入帳戶和換到的金額";
const TRANSFER_HAS_NO_CURRENCY = "轉帳沒有幣別，金額的幣別就是轉出和轉入帳戶的幣別";
const KIND_CHANGED = "轉帳不能改成支出或收入，支出和收入也不能改成轉帳";

export const REQUIRED = {
  kind: "種類只有支出（expense）、收入（income）、轉帳（transfer）",
  date: "交易日必須是 YYYY-MM-DD 格式的日期",
  item: "品項必須是字串",
  amount: "金額必須是大於 0 的數字，外幣最多兩位小數",
  categoryId: "必須選擇小類",
  fromAccountId: "必須選擇轉出帳戶",
  toAccountId: "必須選擇轉入帳戶",
};

const missing = (key: keyof typeof REQUIRED): never => {
  throw validationError(REQUIRED[key]);
};

function enteredAmount(tx: EntryTransaction): number {
  if (tx.kind === "transfer") return tx.foreign?.amount ?? tx.exchange?.from.amount ?? tx.amount;
  if (tx.foreign) return tx.foreign.amount;
  if (tx.amount === null) throw new Error(`台幣交易 ${tx.id} 沒有金額`);
  return tx.amount;
}

export function resolveFields(provided: Partial<TransactionFields>, current: EntryTransaction | null): Fields {
  const common: Common = {
    date: provided.date ?? current?.date ?? missing("date"),
    item: provided.item ?? current?.item ?? missing("item"),
    note: provided.note !== undefined ? provided.note : (current?.note ?? null),
    amount: provided.amount ?? (current ? enteredAmount(current) : missing("amount")),
    tagIds: provided.tagIds ?? current?.tags.map((t) => t.id) ?? [],
  };
  const kind = provided.kind ?? current?.kind ?? missing("kind");
  if (kind === "transfer") {
    if (current && current.kind !== "transfer") throw validationError(KIND_CHANGED);
    return transferFields(provided, current, common);
  }
  if (current?.kind === "transfer") throw validationError(KIND_CHANGED);
  return categorizedFields(provided, kind, current, common);
}

function transferFields(provided: Partial<TransactionFields>, current: TransferTransaction | null, common: Common): Fields {
  const brought = (key: "paymentAccountId" | "paymentMethod" | "homeAmount") =>
    provided[key] !== undefined && (current !== null || provided[key] !== null);
  if (provided.categoryId !== undefined || brought("paymentAccountId") || brought("paymentMethod") || brought("homeAmount")) {
    throw validationError(TRANSFER_HAS_NO_CATEGORY);
  }
  if (provided.currency !== undefined) throw validationError(TRANSFER_HAS_NO_CURRENCY);
  const fromAccountId = provided.fromAccountId ?? current?.fromAccount.id ?? missing("fromAccountId");
  const toAccountId = provided.toAccountId ?? current?.toAccount.id ?? missing("toAccountId");
  const sameAccounts = current !== null && fromAccountId === current.fromAccount.id && toAccountId === current.toAccount.id;
  return {
    kind: "transfer",
    ...common,
    fromAccountId,
    toAccountId,
    toAmount: provided.toAmount !== undefined ? provided.toAmount : sameAccounts ? (current.exchange?.to.amount ?? null) : null,
  };
}

function categorizedFields(
  provided: Partial<TransactionFields>,
  kind: CategoryKind,
  current: CategorizedTransaction | null,
  common: Common,
): Fields {
  if (provided.fromAccountId !== undefined || provided.toAccountId !== undefined || provided.toAmount !== undefined) {
    throw validationError(CATEGORIZED_HAS_NO_TRANSFER);
  }
  if (kind === "income" && provided.paymentMethod != null) throw validationError("收入沒有付款方式");
  const categoryId = provided.categoryId ?? current?.category.id ?? missing("categoryId");
  const currentCurrency = current && (current.foreign?.currency ?? HOME_CURRENCY);
  const currency = provided.currency ?? currentCurrency ?? HOME_CURRENCY;
  if (current && currency !== currentCurrency && provided.amount === undefined) {
    throw validationError("換幣別時要一起帶金額");
  }
  const paymentAccountId = provided.paymentAccountId ?? current?.paymentAccount.id ?? null;
  const keepsPaid =
    current !== null &&
    currency === current.foreign?.currency &&
    paymentAccountId === current.paymentAccount.id &&
    (provided.paymentMethod ?? current.paymentMethod) === "epay";
  return {
    kind,
    ...common,
    categoryId,
    currency,
    paymentAccountId,
    paymentMethod: provided.paymentMethod ?? null,
    homeAmount: provided.homeAmount !== undefined ? provided.homeAmount : keepsPaid ? current.homeAmount : null,
  };
}
