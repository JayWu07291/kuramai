---
status: superseded by ADR-0040, ADR-0041
---

> 本決定已由 ADR-0040 與 ADR-0041 取代；保留條款已搬遷至 ADR-0040（DPAPI 不退明文、無憑證不開瀏覽器、寫入不要求互動確認文字）、ADR-0041（顯式 `--env prod|test` 無預設值、不讀環境變數）與 ADR-0015（`--env prod` 防護 hook 唯讀白名單）。

# CLI 用 OAuth loopback 登入，正式環境不用 service token

CLI `kuramai` 的匯入、類別、備份和還原都要連到正式環境的 Worker。CLI 用登入套件 `auth/` 走 OAuth PKCE，redirect 到 `http://127.0.0.1:<port>`，使用者在瀏覽器用 Google 帳號登入 Access。token 每個環境 1 個檔案，放在 `%APPDATA%\kuramai\`，用 DPAPI 加密。（#353）

## Considered Options

- **正式環境的 Access service token**：它長期有效，拿到檔案就能寫入真實資料。各家 CLI 只在 CI 用 service token，這個專案的 CI 不寫入正式環境。
- **`cloudflared access login`**：token 是純文字檔，沒有 refresh，沒有 `logout`，而且要另外裝 `cloudflared`。
- **存在 Windows 認證管理員**：每筆最多 2560 bytes，access token 加 refresh token 的 JSON 可能放不下。
- **CLI 寫入正式環境前要求輸入確認文字**：這會擋住之後「AI 透過 CLI 操作」的用法。

## Consequences

- 解不開或寫不進 token 檔案時，CLI 停止並報錯，不改存純文字。DPAPI 防止 token 被複製或同步到雲端，不防同一個 Windows 使用者下的程式，包括 Agent。電腦遺失時，使用者在 Zero Trust 後台撤銷 session。
- 每個子指令都必須寫 `--env local|test|prod`，沒有預設值。`local` 用 `ACCESS_DEV_BYPASS` 跳過登入。`test` 也走 OAuth；service token 只給重設腳本用（ADR-0018）。
- 沒有有效 token 時，子指令不開瀏覽器，直接失敗，並提示執行 `kuramai login --env <env>`。原因：Agent 執行唯讀的子指令時，不會停下來等使用者登入。`logout` 連不到 Access 時，仍然刪除本機的檔案（ADR-0022）。
- Access 的 Managed OAuth 沒有唯讀和寫入的 scope，所以分開由防護 hook 做：`--env prod` 的子指令只有唯讀白名單交給一般的權限規則，其他的回 `"ask"`（ADR-0015）。
- 還原經過 Worker，用同一套登入，不用 `cf d1` 和 Cloudflare API token。Worker 能先檢查 D1 是不是空的。
