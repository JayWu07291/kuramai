---
status: superseded by ADR-0040
---

> 本決定已由 ADR-0040 取代（移除 Cloudflare Access OAuth PKCE 登入套件）。

# 登入套件的 refresh 同時只有 1 個，進行中的登入存在 Secrets

登入套件（`auth/`）同時只做 1 個 refresh：Access 每次都換新的 refresh token（rotation），每次 rotation 必須從最新的 refresh token 開始。進行中的登入（PKCE verifier 和 state）存在 Secrets，不存在記憶體：使用者在瀏覽器登入時，iOS 可以結束 APP。流程照 #135 和 #231 I 節。

## Consequences

- 帶 token 的 HTTP client 不跟著轉址。原因：Access 對沒有 token 的請求，可以轉到登入頁。
- 收到 401 的 access token 和 Secrets 中的不同時，另一個請求剛更新過。套件直接用 Secrets 中的 token。
- 2026-11-20 在 `kuramai-test` 實測（#233）：rotation 後，舊的 refresh token 仍能 refresh。這是 Access 目前的行為，不是保證。套件不得依賴它。
- 登出時，套件請 Access 作廢 refresh token。連不到 Access 時，套件仍登出，不回報作廢失敗。原因：作廢只是多一層保護，refresh token 會自己過期。
- Worker 回 401 時，畫面狀態轉到「需要重新登入」。原因：登入套件收到 401 時，已經更新 token 並重送 1 次。重送仍是 401，表示 Access 拒絕新的 token。
