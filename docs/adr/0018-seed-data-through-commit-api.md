# 種子資料走真的寫入路徑，重設只收本機和測試環境

`scripts/reset-db.ts` 把 Worker 的 D1 重設成種子資料。種子資料由規則套件算出（`go run ./cmd/seed`），再依序送到 `POST /api/commit`，腳本不直接寫 SQL。重設只收本機和測試環境：正式環境的資料是真的。（#168、#208，#148 決定 2）

理由：

- 種子資料走真的寫入路徑，Worker 的格式檢查和月彙總也跑過 1 次。
- 規則只有 1 份。種子資料不另外算 1 次分錄。

## Consequences

- `cmd/seed` 寫出送出的 JSON 陣列。第 i 個（從 0 開始）送出的 `ledgerVersion` 是 i。重設後的帳本版本號等於送出的數目。
- 「今天」是台灣時間的日期，和 APP 相同。`cmd/seed` 不看執行它的電腦的時區。
- 腳本先檢查送出需要的設定，再清空 D1。設定不完整時，D1 保持原樣。
- 清空測試環境的 D1 時，腳本刪掉全部資料表，包含記錄 migration 的 `d1_migrations`，再重新套用全部 migration。
  - `_cf_` 開頭的資料表屬於 D1，腳本不得刪。
  - 腳本倒過來刪：後建立的資料表大多參照先建立的。
  - 外鍵延到最後才檢查：全部刪完時，沒有違反外鍵的列。
  - 刪完後還有資料表時，腳本停止，不在沒清空的 D1 上套用 migration。
- `cf d1 query` 的輸出讀不懂時，腳本停止，不當成沒有資料。
- 測試環境的送出經過 Access 的 service token，優先由環境變數（`op run --env-file=api/.reset.op.env`）注入，找不到時回退讀取 `api/.reset.vars`（兩者皆由 git 忽略，#200 決定 5、#384）。測試環境的 Worker 網址和 D1 ID 從 git 不追蹤的 `api/.environments.local.json` 讀取（ADR-0036）。
- 預設的主類別、子類別和標籤由 `seed.ParseDefaults` 從 `api/migrations/0005_default_categories.sql` 讀出，Go 不另外抄 1 份。所以改了 migration 時，種子資料跟著改。
- 亂數的種子固定。同一個「今天」產生的資料完全相同。
