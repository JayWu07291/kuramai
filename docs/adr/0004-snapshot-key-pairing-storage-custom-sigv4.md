# 快照金鑰分離、本機憑證儲存與標準庫自寫 SigV4

快照使用 32 bytes `crypto/rand` 金鑰做 `AES-256-GCM` 加密並含 `key_id` 檔頭，正式與測試環境各自獨立。長期復原金鑰（`kuramai-key:v1:`）存於密碼管理員，與一次性配對字串（`kuramai-pair:v1:`）分離。R2 的 4 支 S3 操作用 Go 標準庫自寫 SigV4。

## Considered Options

- **把配對字串當成復原金鑰**：配對字串包含 R2 token，輪換或撤銷 R2 token 會讓備份字串一起失效。兩者分離後，更換 token 不影響舊加密快照解密。
- **裝置遺失只換 token，或輪換時帶全部歷史金鑰**：只換 token 無法阻擋離線失竊裝置解密未來新密文。帶歷史金鑰會膨脹 QR 與 Keychain，並擴大舊金鑰曝露面。
- **使用 `aws-sdk-go-v2` 或 `minio-go` 取代自寫 SigV4**：`windows/amd64` 基準 5.82 MB 下，自寫 SigV4 僅 5.95 MB（+0.13 MB，0 個外部套件）。`aws-sdk-go-v2` 達 8.16 MB（+2.34 MB，12 個 module），`minio-go` 達 8.22 MB（+2.40 MB，19 個 module）。
- **Windows 改用 `mygo.Secrets`**：Windows Credential Manager 單筆上限 2,560 bytes，且不在 `%LOCALAPPDATA%\kuramai\`，無法與本機資料夾一致管理。
- **iPhone 配對時直接比對 bundle ID**：SideStore 免費簽章會將 bundle ID 改寫為 `<bundleID>.<teamID>`，寫死 bundle ID 會在更換 Apple ID 後失效。系統改比對 CI `-ldflags` 注入的 `channel`。

## Consequences

- iPhone 憑證存於 `mygo.Secrets`（iOS Keychain）並比對 `channel`。PC 憑證以 Windows DPAPI 加密存於 `%LOCALAPPDATA%\kuramai\*.creds`，不得退回明文。
- PC 配對支援終端機 QR code（不寫磁碟明文檔）與剪貼簿貼上。iPhone 貼上 `kuramai-pair:v1:` 開頭字串後，以下 3 種情境都必須呼叫 `mygo.Clipboard.Clear()` 清空剪貼簿：
  - 配對成功
  - 配對失敗
  - 關閉貼上表單
- 公開 `.ipa` 不得內嵌私有 R2 設定。
- CLI 缺憑證或主要同步操作遇 `403` 時直接回錯，不得自動開瀏覽器（背景清理例外見 ADR-0003）。
- CLI 寫入不得要求互動確認文字，防止阻擋自動化工具。
- SideStore 更換 Apple ID 會改變 team ID，導致容器清空且讀不到舊 Keychain。復原必須仰賴 R2 快照與密碼管理員中的復原金鑰。
