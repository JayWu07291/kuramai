# iOS 建置以純 OpenSSL 產生假簽章交由 SideStore 重簽

CI 建置 `.ipa` 時不購買 Apple Developer 憑證，也不 patch 上游 MyGO 建置腳本。`app/ios/make-fake-signing.sh` 只用 `openssl` 產生自簽憑證與萬用字元假 provisioning profile（`FAKETEAM00.*`）。建置完成後，使用者端 SideStore 以免費 Apple ID 重簽安裝。

## Considered Options

- **修改上游 MyGO 跳過 Xcode 簽章步驟**：每次升級 MyGO 都必須維護 patch，違反跟隨上游 release 的原則（ADR-0016）。

## Consequences

- macOS `security import` 無法讀 OpenSSL 3 與 4 預設的 PBES2/AES PKCS#12。腳本必須指定 `-keypbe PBE-SHA1-3DES -certpbe PBE-SHA1-3DES -macalg sha1`（3DES 位於預設 provider）。
- 上游 MyGO 用 `security find-identity -v -p codesigning` 篩選受信任憑證。`ios.yml` 必須將憑證加入 `/Library/Keychains/System.keychain` 並設為 `trustRoot`。
- 腳本在 Windows Git Bash 執行時必須設 `MSYS_NO_PATHCONV=1`，防止 Git Bash 將 `/CN=...` 轉成 Windows 路徑。
- `app/ios/mygo.json` 的 `name` 必須是純 ASCII，中文名稱曾使 Xcode 建置失敗。
