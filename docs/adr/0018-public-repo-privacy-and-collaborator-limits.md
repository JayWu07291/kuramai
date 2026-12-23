# 公開 Repo 僅限合作者互動並以 `privacy-guard` 隔離機密

本 repo 公開後只限合作者開啟 Issue 與 PR。所有 CI 改用 GitHub-hosted runner，移除本機 self-hosted runner。`cmd/check` 的 `privacy-guard` 負責在本機與 CI 執行確定性機密掃描。

## Considered Options

- **保留本機 WSL self-hosted runner**：外部可以 fork 公開 repo。若設定異動或誤加合作者，未審查程式碼會在本機任意執行。
- **讓 `privacy-guard` 直接解密 `%LOCALAPPDATA%\kuramai\*.creds` 當黑名單**：此做法擴大 lint 與測試工具接觸正式憑證的風險面。工具改讀獨立的 `.privacy-local.json`，JSON 格式錯誤時採 fail-closed 報錯，防止靜默跳過檢查。
- **在 repo 或公開 `.ipa` 寫入環境網址**：此舉暴露私有帳號端點，並讓外部掃描消耗免費額度。

## Consequences

- 下列機密與識別碼不得寫入追蹤檔案或公開 `.ipa`：
  - 雲端帳號識別碼與私有 R2 網址
  - 公開 R2 發布金鑰（只存 GitHub Secrets）
  - 私有同步憑證與配對機密（只存本機安全儲存或密碼管理員，不進 CI）
- `privacy-guard` 在本機與 `ci.yml` 掃描追蹤檔案，在 `pr-body.yml` 掃描 PR 內文，並讀取 git 忽略的 `.privacy-local.json`。
- 使用者自行將 SideStore source 網址（`<R2_PUBLIC_URL>/ios/source.json`）保存在私密筆記或密碼管理員，不得寫入 repo。
- `cmd/check/privacy_guard.go` 與單元測試維護具體靜態規則與禁追蹤檔清單。`privacy_guard_test.go` 只豁免靜態樣本規則，仍必須受 `.privacy-local.json` 實際值檢查。
