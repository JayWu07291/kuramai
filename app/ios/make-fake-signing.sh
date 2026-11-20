#!/usr/bin/env bash
# 假簽章（#229 的做法 1）：產生自簽的程式碼簽章憑證和假的 provisioning profile，讓上游 MyGO 的
# `mygo build -platform ios` 照常簽章。之後由 SideStore 用免費 Apple ID 重新簽章。
# APP 加入需要 entitlement 的插件時，profile 的 Entitlements 必須加上同一個鍵：
# 上游的 signingEntitlements 會檢查。
#
# 用法：make-fake-signing.sh <輸出資料夾>
# 輸出：
#   key.pem、cert.pem   自簽憑證（Extended Key Usage 是 codeSigning）
#   identity.p12        給 macOS keychain 匯入，密碼是 $P12_PASSWORD（預設 fake）
#   fake.mobileprovision 用 cert.pem 簽的 CMS（DER），內容是 profile.plist
#
# 只用 openssl，所以在 Windows 的 Git Bash 也能跑。keychain 的步驟在 workflow 裡。
# profile 為什麼這樣寫，見 #229 的解決紀錄「做法 1 的指令和檔案」和 docs/agents/mygo.md 的 Local patch。
set -euo pipefail

out=${1:?用法：make-fake-signing.sh <輸出資料夾>}
team=FAKETEAM00
password=${P12_PASSWORD:-fake}
mkdir -p "$out"
cd "$out"

# Git Bash 會把 -subj 的 /CN=... 當成路徑轉換。
export MSYS_NO_PATHCONV=1

openssl req -x509 -newkey rsa:2048 -nodes -sha256 -days 3650 \
  -keyout key.pem -out cert.pem \
  -subj "/CN=kuramai fake signing ($team)/OU=$team/O=kuramai" \
  -addext "keyUsage=critical,digitalSignature" \
  -addext "extendedKeyUsage=critical,codeSigning" 2>/dev/null

# macOS 的 security import 讀不了 OpenSSL 3 以後預設的 PKCS#12 加密（PBES2/AES）。
# 不看 openssl 的版本，直接指定舊的演算法。3DES 在 default provider 裡，不需要 legacy provider。
openssl pkcs12 -export -keypbe PBE-SHA1-3DES -certpbe PBE-SHA1-3DES -macalg sha1 \
  -inkey key.pem -in cert.pem \
  -name "kuramai fake signing" -out identity.p12 -passout "pass:$password"

cert_b64=$(openssl x509 -in cert.pem -outform DER | openssl base64 -A)
uuid=$(openssl rand -hex 16 | sed -E 's/(.{8})(.{4})(.{4})(.{4})(.{12})/\1-\2-\3-\4-\5/' | tr '[:lower:]' '[:upper:]')
now=$(date -u +%Y-%m-%dT%H:%M:%SZ)

cat > profile.plist <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>AppIDName</key><string>kuramai fake wildcard</string>
  <key>ApplicationIdentifierPrefix</key><array><string>$team</string></array>
  <key>CreationDate</key><date>$now</date>
  <key>Platform</key><array><string>iOS</string></array>
  <key>DeveloperCertificates</key><array><data>$cert_b64</data></array>
  <key>Entitlements</key>
  <dict>
    <key>application-identifier</key><string>$team.*</string>
    <key>com.apple.developer.team-identifier</key><string>$team</string>
  </dict>
  <key>ExpirationDate</key><date>2036-01-01T00:00:00Z</date>
  <key>Name</key><string>kuramai fake app-store</string>
  <key>TeamIdentifier</key><array><string>$team</string></array>
  <key>TeamName</key><string>kuramai fake</string>
  <key>TimeToLive</key><integer>3650</integer>
  <key>UUID</key><string>$uuid</string>
  <key>Version</key><integer>1</integer>
</dict>
</plist>
EOF

openssl cms -sign -nodetach -binary -outform DER \
  -signer cert.pem -inkey key.pem -in profile.plist -out fake.mobileprovision

echo "uuid=$uuid"
echo "sha1=$(openssl x509 -in cert.pem -noout -fingerprint -sha1 | sed 's/.*=//; s/://g')"
