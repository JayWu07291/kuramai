# 假簽章只用 openssl，PKCS#12 用舊的演算法

iOS 的建置用假簽章（#229 的做法 1）。`app/ios/make-fake-signing.sh` 產生自簽的程式碼簽章憑證和假的 provisioning profile。上游 MyGO 的 `mygo build -platform ios` 用它們照常簽章。安裝時，SideStore 用免費 Apple ID 重新簽章。

## Consequences

- 腳本只用 openssl。所以 Windows 的 Git Bash 也可以執行它。
- 匯入 macOS keychain 的步驟在 `.github/workflows/ios.yml`，不在腳本裡。
- 腳本設定 `MSYS_NO_PATHCONV=1`。
  - 原因：Git Bash 把 `-subj` 的 `/CN=...` 當成路徑轉換。
- `identity.p12` 必須用 `PBE-SHA1-3DES` 和 `sha1` 的 MAC。
  - 原因：macOS 的 `security import` 讀不了 OpenSSL 3 以後預設的 PKCS#12 加密（PBES2/AES）。
  - 腳本直接指定舊的演算法。
  - 腳本不看 openssl 的版本。
  - 3DES 在 default provider 裡。腳本不需要 legacy provider。
- profile 的內容照 #229 的解決紀錄「做法 1 的指令和檔案」。
