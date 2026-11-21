# 登入套件用 Access 的 Managed OAuth，refresh 同時只有 1 個

登入套件（`auth/`）用 Cloudflare Access 的 Managed OAuth 登入新 Worker（#231 I 節）。APP 是 public client，沒有 client secret。套件只用標準函式庫的 `net/http`，所以 Windows APP 之後用同一份程式。秘密資料的儲存和打開瀏覽器由平台給。

## 流程

1. 套件讀 discovery。
2. 第一次登入時，套件用 dynamic client registration 註冊 client。
3. 套件用瀏覽器走授權碼流程。PKCE 只用 S256。
4. APP 收到回呼網址後，套件換 token。
5. 之後的請求帶 `Authorization: Bearer oauth:…`（Access 發的 access token）。
6. 收到 401 時，套件用 refresh token 更新 1 次，再重送。重送仍是 401 時，套件照樣回傳，不再更新。

Access 每次發 token 都換新的 refresh token（rotation，#135 在真的 Access 上看到）。

## Consequences

- 進行中的登入（PKCE verifier 和 state）存在 Secrets，不存在記憶體。
  - 原因：使用者在瀏覽器登入時，iOS 可以結束 APP。
- state 用過 1 次就作廢。同一個回呼網址不得再用。
- 帶 token 的 HTTP client 不跟著轉址。
  - 原因：Access 對沒有 token 的請求，可以轉到登入頁。
- 登出時，套件請 Access 作廢 refresh token。連不到 Access 時，套件仍登出，不回報作廢失敗。
  - 原因：作廢只是多一層保護。refresh token 會自己過期。
  - 套件不回報作廢的失敗：#263 追蹤這個做法。
- Access 拒絕 refresh token 時（400 或 401，`invalid_grant`），套件刪掉 token，留下 `client_id`。
  - 下次登入不用再註冊 client。
  - 畫面顯示「需要重新登入」（`auth.ErrLoginRequired`）。
- 同時只有 1 個 refresh。
  - 原因：每次 rotation 必須從最新的 refresh token 開始。
  - 收到 401 的 access token 和 Secrets 裡的不同時，另一個請求剛更新過。套件直接用 Secrets 裡的 token。
- 2026-11-20 在 `kuramai-test` 實測（#233）：rotation 後，舊的 refresh token 仍能 refresh（200）。
  - 所以拿到新的 token 後、存進 Secrets 前 APP 當掉，使用者也不會登出。
  - 這是 Access 目前的行為，不是保證。套件不得依賴它。
- 測試用的假 Access（`auth/fake_access_test.go`）照 #135 看到的行為：
  - public client 必須帶 PKCE。
  - 授權碼交換和 refresh 都回新的 refresh token。
  - 無效的 access token 回 401。
