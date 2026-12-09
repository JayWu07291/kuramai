# 快照以 32 bytes 隨機金鑰加 key_id 檔頭加密，採 QR／剪貼簿配對與自寫 SigV4

R2 儲存加密後的帳本快照，必須在無付費服務且支援本機 AI Agent 非互動執行 CLI 的前提下，兼顧裝置配對便利性、失竊換鎖與公開 `.ipa` 零機密邊界。本決定取代 ADR-0001、ADR-0022 與 ADR-0035。

## Considered Options

- **引入 `aws-sdk-go-v2` 或 `minio-go`**：實測 Windows 執行檔多 2.34 至 2.40 MB、新增 12 至 19 個外部 module，而本系統只需 4 支 S3 操作。
- **Windows PC 改用 `mygo.Secrets`（Windows Credential Manager）**：單筆上限 2560 bytes，且不在 `%LOCALAPPDATA%\kuramai\` 目錄內。
- **復原金鑰直接等同配對字串**：更換 R2 token 時會讓備份字串失效，與不可再生的加密金鑰耦合。

## Consequences

- **金鑰與檔頭**：快照加密金鑰為 PC CLI 以 `crypto/rand` 產生的 32 bytes 隨機金鑰，直接用於 `AES-256-GCM`（不經 KDF），正式與測試環境各自獨立。快照檔頭含 magic bytes、格式版本、`key_id` 與 12-byte `GCM nonce`，支援金鑰輪換與歷史快照解密。同環境內 iPhone 與 PC 共用 1 把只限該 bucket 的 R2 Object Read & Write token。公開 SideStore `.ipa` 絕不內嵌任何私有 R2 設定（ADR-0014、ADR-0036）。
- **雙端安全存放與非互動邊界**：iPhone 存於 `mygo.Secrets`（iOS Keychain，正式與測試 APP 依 bundle ID 隔離）。Windows PC 存於 `%LOCALAPPDATA%\kuramai\` 的 DPAPI 加密檔（`prod.creds`、`test.creds`，透過 `golang.org/x/sys/windows` 的 `CryptProtectData`／`CryptUnprotectData` 實作，0 CGO）。DPAPI 解不開或寫不進時必須停止報錯，不得退回明文；DPAPI 不防同 Windows 使用者下的程式（含 Agent）。CLI 寫入前不要求互動式確認文字以免阻擋 AI 使用，缺少憑證或收到 `403` 時不開瀏覽器，直接失敗並提示配對或更新（承接 ADR-0035）。
- **配對與復原金鑰**：PC 傳進 iPhone 同時支援終端機 QR code（不寫磁碟明文檔，iPhone 以 `mygo/plugins/camera` 掃描）與剪貼簿貼上（凡貼上 `kuramai-pair:v1:` 開頭字串，無論成功或失敗皆主動呼叫 `mygo.Clipboard.Clear()` 清空剪貼簿）。兩者共用 `kuramai-pair:v1:` 配對字串，強制比對 `env` 與 CI 注入的 `channel`（不寫死 bundle ID，ADR-0014）。復原金鑰（`kuramai-key:v1:`，含 `key_id` 與校驗碼）只含加密金鑰，獨立存入 1Password。
- **裝置遺失與換鎖**：撤銷 R2 token 後，在留存裝置換新 token、輪換新 `key_id` 加密金鑰、立刻上傳新快照再重新配對。配對字串只帶目前有效金鑰；舊復原金鑰留存於 1Password 供 30 天鎖定期內還原歷史快照。解除配對或收到 R2 `403` 時，雙端都保留本機 SQLite 帳本並停止自動重試。
- **自寫 SigV4**：S3 客戶端只用 Go 標準庫實作 4 支操作（帶 `If-None-Match: *` 的 `PutObject`、`GetObject`、`ListObjectsV2`、`DeleteObject`），0 外部套件（實測僅增 0.13 MB）。
- **接受的代價**：自寫 SigV4 必須以 AWS 官方測試向量與測試 R2 bucket 整合測試驗證。還原換鎖前歷史快照時，必須另行匯入 1Password 的舊復原金鑰。
