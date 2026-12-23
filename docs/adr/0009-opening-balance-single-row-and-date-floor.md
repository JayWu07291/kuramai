# 期初餘額存為單筆交易列且所有交易不得早於開帳日

帳本不設 equity 帳戶，每個付款帳戶的期初餘額存成 1 筆 `kind = opening_balance` 交易列。期初餘額不得刪除（歸零改為 0），任何付款帳戶的交易都不得早於開帳日。開帳日亦不得往後改到最早交易之後。

## Considered Options

- **新增系統子類別「期初餘額」**：月收支與分類統計的每支 SQL 都必須特別排除該子類別，容易遺漏出錯。
- **接受早於開帳日的交易但不計入餘額**：帳戶餘額會與 `rules.BookBalance` 出現落差，並迫使系統留著歷史匯入特例。

## Consequences

- 期初餘額交易列固定套用以下欄位值（外幣帳戶只記原幣）：
  - `id`：`opening-balance-<帳戶 ID>`
  - `subcategory_id`：`NULL`
  - `account_delta`：`+amount`
  - `subcat_amount`：`0`
