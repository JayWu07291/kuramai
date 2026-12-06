# 公開 Repo 採僅合作者協作，並隔離所有基礎設施識別碼與個人隱私

這個專案已轉為 GitHub Public Repo，且 Issue 與 PR 建立權限設為僅合作者。程式碼公開展示，但不對外受理外部 Issue 或 PR。Repo 公開後，程式碼、文件、commit、Issue、PR 和 GitHub Actions 執行輸出都對全世界唯讀可見。因此決定把實際的雲端識別碼抽離出 repo，停止使用本機 self-hosted runner，並規定所有公開文字不得含個人隱私。

## Considered Options

- **維持硬編碼 URL 與 D1 ID，只靠 Cloudflare Access 保護**：Access 仍能擋下未授權的資料存取。但公開真實 `workers.dev`、`cloudflareaccess.com` 和 `r2.dev` 網址會增加免費額度被掃描耗盡的風險，也會暴露個人子網域和 R2 檔案。
- **保留本機 WSL self-hosted runner，靠僅合作者限制阻擋外部 PR**：外部使用者仍可以 fork repo；限制政策變動或誤加合作者時，本機電腦會面臨任意程式碼執行的風險。

## Consequences

- **雲端設定不進 git**：實際的 Access team domain、Worker 網址和 D1 ID 放在 git 忽略的 `api/.environments.local.json`。公開 repo 只保留格式範例 `api/environments.example.json`。本機開發（`--mode development`）和測試（`--mode test`）不需要這份檔案。
- **CI 一律使用 GitHub-hosted runner**：`ci.yml` 和 `pr-body.yml` 執行在 `ubuntu-latest`（ADR-0021），不掛載本機 runner，`.github/runner/` 腳本從 repo 移除。
- **GitHub Actions 識別碼只放 Secrets**：`CLOUDFLARE_ACCOUNT_ID`、`R2_BUCKET`、`R2_PUBLIC_URL`、`PROD_WORKER_URL` 和 `TEST_WORKER_URL` 全部存在 GitHub Secrets，不放進 Repository Variables，避免在公開執行輸出中明文顯示。
- **公開文字的隱私規則與機械檢查**：所有新增的 commit、Issue、PR、ADR 和文件都不得寫入真實個人 Email、本機路徑、個人往來銀行或作息細節、雲端帳號 ID、真實環境網址或含個人資料的截圖。commit 的 author email 使用 GitHub noreply 地址。這條規則不仰賴提示詞：由 `scripts/privacy-guard.ts` 在 `pnpm check`、`ci.yml`（包含只改文件的 PR）和 `pr-body.yml` 強制檢查，並在本機存在 `api/.environments.local.json` 時自動比對實際的環境網址、前綴與 D1 ID。
- **既有公開紀錄的邊界**：把 Issue 和 PR 設為僅合作者只限制新建和留言，不隱藏已存在的 Issue 和 PR；既有紀錄和舊 commit 的清理另由使用者評估執行。
