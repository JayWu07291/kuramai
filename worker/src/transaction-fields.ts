import { HOME_CURRENCY } from "./currency";
import { validationError } from "./errors";
import type { CategoryKind } from "./transaction-kinds";
import type { CategorizedTransaction, EntryTransaction, TransferTransaction } from "./transaction-read";
import type { NewCategorized, NewTransfer, TransactionFields } from "./transactions";

/**
 * 欄位怎麼組成一筆完整的交易（#107）：新增和修改都經過 resolveFields。這裡只管欄位之間的規則，
 * 每個欄位的 JSON 型別由 validation.ts 檢查；要查 D1 的（預設付款帳戶、付款方式合不合帳戶）由 resolvePayment 處理，
 * 帳戶和幣別的組合由記帳規則（entry-rules.ts）處理。
 */

/** 寫入一筆交易需要的完整欄位。 */
export type Fields = Omit<NewCategorized, "id" | "source"> | Omit<NewTransfer, "id" | "source">;

type Common = Pick<Fields, "date" | "item" | "note" | "amount" | "tagIds">;

const TRANSFER_HAS_NO_CATEGORY = "轉帳沒有小類、付款帳戶、付款方式和實際台幣金額，請改用轉出和轉入帳戶";
const CATEGORIZED_HAS_NO_TRANSFER = "支出和收入沒有轉出、轉入帳戶和換到的金額";
const TRANSFER_HAS_NO_CURRENCY = "轉帳沒有幣別，金額的幣別就是轉出和轉入帳戶的幣別";
const KIND_CHANGED = "轉帳不能改成支出或收入，支出和收入也不能改成轉帳";

/** 新增時沒帶必填欄位的訊息。validation.ts 檢查這些欄位的型別時也用同一則，沒帶和帶錯回一樣的訊息。 */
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

/** 使用者輸入的金額：外幣交易是原幣金額，轉帳是轉出帳戶的幣別，台幣交易是台幣金額。 */
function enteredAmount(tx: EntryTransaction): number {
  if (tx.kind === "transfer") return tx.foreign?.amount ?? tx.exchange?.from.amount ?? tx.amount;
  if (tx.foreign) return tx.foreign.amount;
  if (tx.amount === null) throw new Error(`台幣交易 ${tx.id} 沒有金額`);
  return tx.amount;
}

/**
 * 寫入要用的完整欄位。provided 是請求裡有帶的欄位（已通過型別檢查）；current 是修改時原本的交易，新增時是 null。
 * 新增時沒帶的欄位用預設值，修改時沿用原本的值。轉帳和支出、收入之間不能互改。
 */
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
  // 新增時這三個欄位的預設值就是 null，帶 null 等於沒帶。
  const brought = (key: "paymentAccountId" | "paymentMethod" | "homeAmount") =>
    provided[key] !== undefined && (current !== null || provided[key] !== null);
  if (provided.categoryId !== undefined || brought("paymentAccountId") || brought("paymentMethod") || brought("homeAmount")) {
    throw validationError(TRANSFER_HAS_NO_CATEGORY);
  }
  if (provided.currency !== undefined) throw validationError(TRANSFER_HAS_NO_CURRENCY);
  const fromAccountId = provided.fromAccountId ?? current?.fromAccount.id ?? missing("fromAccountId");
  const toAccountId = provided.toAccountId ?? current?.toAccount.id ?? missing("toAccountId");
  // 換了帳戶時，原本換到的金額可能是另一個幣別的數字，不沿用。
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
  // 原本的金額是另一個幣別的數字，換幣別時沿用會把日圓 180 當成台幣 180。
  if (current && currency !== currentCurrency && provided.amount === undefined) {
    throw validationError("換幣別時要一起帶金額");
  }
  // 新增時沒帶付款帳戶是 null，由 resolvePayment 用預設的付款帳戶。
  const paymentAccountId = provided.paymentAccountId ?? current?.paymentAccount.id ?? null;
  // 電子支付付外幣的實際台幣金額：幣別、付款帳戶和付款方式都沒換時沿用，換了就要重新帶。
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
    // 沒帶付款方式時是 null，由 resolvePayment 沿用原本的付款方式或改用帳戶允許的。
    paymentMethod: provided.paymentMethod ?? null,
    homeAmount: provided.homeAmount !== undefined ? provided.homeAmount : keepsPaid ? current.homeAmount : null,
  };
}
