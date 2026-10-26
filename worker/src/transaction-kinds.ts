/** 記在小類上的交易種類。 */
export type CategoryKind = "expense" | "income";

/** 期初餘額交易的 kind。它不是支出、收入或轉帳，不出現在交易列表，也不計入月支出和月收入。 */
export const OPENING_BALANCE_KIND = "opening_balance";

/**
 * 現金盤點交易的 kind：差額記在「未記錄的現金支出」，計入月支出，但不是使用者記的支出。
 * 出現在交易列表上，可以刪除；修改時改的是實際金額（cash-count.ts 的 recountCash），不能用一般交易的 PATCH。
 */
export const CASH_COUNT_KIND = "cash_count";

/** 轉帳在使用者自己的兩個付款帳戶之間移動，不算支出也不算收入（GLOSSARY「轉帳」）。 */
export type Kind = CategoryKind | "transfer";

/** 記帳的裝置：也是稽核紀錄的操作者。 */
export type Source = "mobile" | "web";
