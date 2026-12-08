# 公開 Repo 採僅合作者協作，並隔離所有基礎設施識別碼與個人隱私

這個專案已轉為 GitHub Public Repo，且 Issue 與 PR 建立權限設為僅合作者。程式碼公開展示，但不對外受理外部 Issue 或 PR。Repo 公開後，程式碼、文件、commit、Issue、PR 和 GitHub Actions 執行輸出都對全世界唯讀可見。因此決定把實際的雲端識別碼抽離出 repo，停止使用本機 self-hosted runner，並規定所有公開文字不得含個人隱私。（#411、#412）

## Considered Options

- **維持硬編碼雲端識別碼與 URL**：公開真實帳號 ID、私有 R2 bucket 與公開 `r2.dev` 網址會增加免費額度被掃描耗盡的風險，也會暴露個人子網域與私有端點。
- **保留本機 WSL self-hosted runner，靠僅合作者限制阻擋外部 PR**：外部使用者仍可以 fork repo；限制政策變動或誤加合作者時，本機電腦會面臨任意程式碼執行的風險。

## Consequences

- **雲端識別碼不進 git**：本機實際值黑名單改讀 repo 根目錄下 git 忽略的 `.privacy-local.json`，只放 Cloudflare account ID 與正式／測試 2 個私有 bucket 名稱，不讀取或解密 `%LOCALAPPDATA%\kuramai\*.creds` DPAPI 憑證檔（檔案不存在時靜默略過本機黑名單，仍執行靜態規則）。
- **CI 一律使用 GitHub-hosted runner**：`ci.yml` 和 `pr-body.yml` 執行在 `ubuntu-latest`（ADR-0021），不掛載本機 runner。
- **GitHub Actions 識別碼只放 Secrets**：`CLOUDFLARE_ACCOUNT_ID`、`R2_BUCKET`、`R2_PUBLIC_URL`、`R2_ACCESS_KEY_ID` 和 `R2_SECRET_ACCESS_KEY` 全部存在 GitHub Secrets，不放進 Repository Variables，避免在公開執行輸出中明文顯示。公開 SideStore `.ipa` 絕不內嵌任何私有 R2 設定（ADR-0014、ADR-0040）。
- **公開文字的隱私規則與純 Go 機械檢查**：所有新增的 commit、Issue、PR、ADR 和文件都不得寫入真實個人 Email、本機路徑、個人往來銀行或作息細節、雲端帳號 ID、真實環境網址或含個人資料的截圖。commit 的 author email 使用 GitHub noreply 地址。這條規則不仰賴提示詞：由純 Go `privacy-guard`（`go run ./cmd/check privacy-guard`，ADR-0041）在 `go run ./cmd/check`、`ci.yml`（包含只改文件的 PR）和 `pr-body.yml` 強制檢查：
  - 保留靜態規則：`pub-*.r2.dev`、個人 Email、本機路徑、通用私鑰／權杖與 workflow 規則（禁用 `self-hosted`、雲端識別碼不得放 `vars`）。
  - 新增靜態規則：攔截 `kuramai-pair:v1:`、`kuramai-key:v1:`、`<32-hex>.r2.cloudflarestorage.com`，以及「上下文關鍵字＋十六進位長度」的 R2 Access Key ID（32 hex）與 Secret Access Key（64 hex），避免誤判 git commit SHA 與檔案 SHA-256。
  - 測試資料與文件白名單：放行 `kuramai-pair:v1:`／`kuramai-key:v1:` 的尖括號佔位符與 `example`／`test-` 範例前綴；放行 `<account_id>`、全 0 與 `0123456789abcdef0123456789abcdef` R2 端點；放行全 0、單字元重複佔位符與 AWS SigV4 官方測試向量；僅 `privacy-guard` 自身測試檔豁免靜態規則（照常檢查 `.privacy-local.json`），其餘套件測試檔不豁免。
  - 禁止追蹤檔案清單：`.privacy-local.json`、`*.creds`、`*.db`、`*.db-wal`、`*.db-shm`、`*.enc`、`.env`、`.env.local`、`.pem`、`.p12`、`.mobileprovision`、`.key`。
- **既有公開紀錄的邊界**：把 Issue 和 PR 設為僅合作者只限制新建和留言，不隱藏已存在的 Issue 和 PR；既有紀錄和舊 commit 的清理另由使用者評估執行。
