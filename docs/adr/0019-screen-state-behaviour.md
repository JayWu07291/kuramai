# 畫面狀態的金額格式、登入按鈕和讀取失敗

畫面狀態（`screen/`）是 2 台 APP 共用的畫面資料和操作（#231 C 節）。這份 ADR 記下它的行為中，程式碼看不出原因的決定。

## 金額

- 新 Worker 回的金額：台幣的單位是元。外幣的單位是原幣的百分之一。
- `Balance.Amount` 是台幣餘額。外幣帳戶另有 `OrigAmount`，是原幣餘額。
- 台幣帳戶的 `AccountRow.Orig` 是空字串。
- `FormatAmount` 的小數位照金額框（`rules.DecimalsOf`）。
- 日圓金額不是 100 的倍數時，`FormatAmount` 仍顯示 2 位小數。這個金額不該出現。出現時，畫面不得吃掉零頭。

## 登入

- `BrowserOpened` 在打開瀏覽器後結束「登入進行中」，登入按鈕恢復可按。
- 原因：使用者可以不登入就回到 APP。這時候 APP 收不到回呼網址。按鈕等回呼網址才恢復時，按鈕一直不能按。
- 新 Worker 回 401 時，`Worker.get` 回 `auth.ErrLoginRequired`。
- 原因：登入套件收到 401 時，已經更新 token 並重送 1 次。重送仍是 401，表示 Access 拒絕新的 token。畫面轉到「需要重新登入」。

## 讀取失敗

- 帳戶頁讀取失敗後，畫面狀態不自動重讀。
- 使用者按「重新讀取」才重讀。
- iPhone 的版面每次畫帳戶頁都呼叫 `NeedsRead`，回 `true` 時開始讀取（`app/ios/layout.go` 的 `accountsView`）。所以失敗後 `NeedsRead` 必須回 `false`。
