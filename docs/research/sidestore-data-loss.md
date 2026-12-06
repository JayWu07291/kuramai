# SideStore 側載的 APP 什麼情況會遺失資料和 Keychain

研究 ticket：[#399](https://github.com/JayWu07291/kuramai/issues/399)。地圖：[#396](https://github.com/JayWu07291/kuramai/issues/396) 的 B 段。

這份文件只收集事實。它不決定備份的做法。

## 來源和版本

- SideStore 原始碼：tag `0.7.0-alpha`（commit `6032424`，GitHub 標為 Latest）。比對用 tag `0.6.3`（最後的穩定版）。
- SideSign（SideStore 的簽章程式庫）：commit `752d1ef`。
- SideStore 文件：`SideStore/SideStore-Docs` commit `bda94bf`。
- AltStore 文件：`altstoreio/FAQ` commit `8408480`。
- MyGO：`github.com/egoist/mygo` v0.10.0（commit `ebde939`），讀 module cache 裡的原始碼。
- Apple：developer.apple.com 的文件、Apple Support 文章、Developer Forums 上 Apple DTS 的回覆。
- 來源類型的標記：「官方文件」、「原始碼」、「未確認」。「未確認」代表沒有官方文件直接寫明，或只有社群回報。

## 總結

| 情況 | 資料容器 | Keychain | 來源類型 |
| --- | --- | --- | --- |
| 7 天簽章過期 | 不刪除；APP 打不開 | 不刪除 | 未確認（文件沒有直接寫，從官方文件推論） |
| 同一個 Apple ID 續簽或更新 | 保留 | 可以讀 | 原始碼、官方文件 |
| 換另一個 Apple ID 重新簽章 | 新的 APP 用新的空容器 | 讀不到舊的項目 | 原始碼、官方文件 |
| 刪除 APP | 刪除 | 實際上保留，但 Apple 不保證 | 官方文件、未確認 |
| 卸載（offload） | 保留 | 保留 | 官方文件；側載 APP 能不能重新安裝是未確認 |
| SideStore 停用（deactivate） | 備份後刪除，啟用時還原 | 不在備份裡 | 原始碼 |

## 1. 7 天簽章過期，和重新簽章

### 事實

- 簽章過期後，APP 打不開。AltStore 文件：「Apps installed with AltStore expire after 7 days, at which point they can no longer be opened.」（[altstore-world/your-altstore.md L23](https://github.com/altstoreio/FAQ/blob/8408480011c19aff6a3e59b4f779b43aecbaf489/altstore-world/your-altstore.md#L23)）。來源類型：官方文件。
- Apple 的文件說，只有「Delete App」會移除 APP 和它的資料：「Delete the app, which removes the app and its related data.」（[Apple Support 108429](https://support.apple.com/en-us/108429)）。來源類型：官方文件。
- SideStore 的文件說，不刪除 APP 而重新側載時，資料會保留：「Re-sideload the apps as usual without removing them from your device, and your data should be fine.」（[troubleshooting.mdx L66–L68](https://github.com/SideStore/SideStore-Docs/blob/bda94bf29c2a785a28a24b10d61127249325fa8b/docs/troubleshooting/troubleshooting.mdx#L66-L68)）。另一處：「Do **NOT** delete the app, if you wish to keep all of your data.」（[common-issues.mdx L87–L89](https://github.com/SideStore/SideStore-Docs/blob/bda94bf29c2a785a28a24b10d61127249325fa8b/docs/troubleshooting/common-issues.mdx#L87-L89)）。來源類型：官方文件。
- AltStore 的文件說，AltStore 本身過期時，不刪除就重新安裝：「if your AltStore expires you can manually refresh it by re-installing AltStore with AltServer **without** deleting AltStore first」（[altstore-world/altserver.md L3](https://github.com/altstoreio/FAQ/blob/8408480011c19aff6a3e59b4f779b43aecbaf489/altstore-world/altserver.md#L3)）。來源類型：官方文件。
- 同一個 Apple ID 續簽時，bundle ID 不變。SideStore 用資料庫裡的 `resignedBundleIdentifier`，條件是 team ID 相同（[FetchProvisioningProfilesOperation.swift L90–L125](https://github.com/SideStore/SideStore/blob/6032424a0e56c1c319762e786099bdd9186a238b/SideStore/Core/Operations/PipelineOperations/FetchProvisioningProfilesOperation.swift#L90-L125)）。資料庫裡沒有紀錄時，SideStore 用相同的規則重新算出 `<原本的 bundle ID>.<team ID>`（[L136–L153](https://github.com/SideStore/SideStore/blob/6032424a0e56c1c319762e786099bdd9186a238b/SideStore/Core/Operations/PipelineOperations/FetchProvisioningProfilesOperation.swift#L136-L153)）。所以結果一樣。來源類型：原始碼。
- APP 預設的 Keychain 存取群組是 application identifier，就是「team ID + bundle ID」。Apple：「Xcode automatically prefixes the bundle ID with your team ID ... The system recognizes this app ID as the name of your app's default keychain access group」（[Sharing access to keychain items among a collection of apps](https://developer.apple.com/documentation/security/sharing-access-to-keychain-items-among-a-collection-of-apps)）。team ID 和 bundle ID 都沒變時，存取群組也沒變。簽章憑證不在這個字串裡。來源類型：官方文件。

### 結論

- 簽章過期不刪除資料容器。「過期時容器還在」沒有官方文件直接寫明。它是從上面的文件推論出來的：只有刪除 APP 會移除資料，而文件都說不刪除就重新側載，資料會保留。來源類型：未確認。
- 用同一個 Apple ID 重新簽章後，bundle ID 和 team ID 不變。所以資料容器和 Keychain 都可以讀。來源類型：原始碼、官方文件。

## 2. 用另一個 Apple ID 重新簽章

### 事實

- 每個 Apple ID 有自己的 team ID。SideStore 預設在 bundle ID 後面加上 team ID：`effectiveParentBundleID + "." + team.identifier`（[FetchProvisioningProfilesOperation.swift L143](https://github.com/SideStore/SideStore/blob/6032424a0e56c1c319762e786099bdd9186a238b/SideStore/Core/Operations/PipelineOperations/FetchProvisioningProfilesOperation.swift#L143)）。`appendTeamID` 的預設值是 `true`（[OperationContexts.swift L261](https://github.com/SideStore/SideStore/blob/6032424a0e56c1c319762e786099bdd9186a238b/SideStore/Core/Operations/OperationContexts.swift#L261)）。來源類型：原始碼。
- 0.6.3 也一樣，而且沒有關閉的選項：`updatedParentBundleID = effectiveParentBundleID + "." + team.identifier // Append just team identifier to make it harder to track.`（[0.6.3 的 FetchProvisioningProfilesOperation.swift L225–L245](https://github.com/SideStore/SideStore/blob/4deda9229c6746234f1ace7df16eb9af9e19f3fd/AltStore/Operations/FetchProvisioningProfilesOperation.swift#L225-L245)）。來源類型：原始碼。
- 舊的 bundle ID 只在「舊紀錄的 team ID 等於現在的 team ID」時沿用（[L105–L108](https://github.com/SideStore/SideStore/blob/6032424a0e56c1c319762e786099bdd9186a238b/SideStore/Core/Operations/PipelineOperations/FetchProvisioningProfilesOperation.swift#L105-L108)）。換 Apple ID 後，team ID 不同，所以 SideStore 算出新的 bundle ID。來源類型：原始碼。
- 0.7.0-alpha 有「Customize AppID」設定，預設關閉（[UserDefaults+AltStore.swift L443](https://github.com/SideStore/SideStore/blob/6032424a0e56c1c319762e786099bdd9186a238b/AltStore/Core/Extensions/UserDefaults%2BAltStore.swift#L443)）。打開後，安裝時可以改 bundle ID，也可以取消「加上 team ID」（[UserCustomizationOperation.swift L23–L37](https://github.com/SideStore/SideStore/blob/6032424a0e56c1c319762e786099bdd9186a238b/SideStore/Core/Operations/PipelineOperations/UserCustomizationOperation.swift#L23-L37)）。來源類型：原始碼。
- iOS 用 bundle ID 分辨 APP。bundle ID 不同時，iOS 當成另一個 APP 安裝，用另一個資料容器。舊的 APP 留在手機上，直到使用者刪除它；它不再續簽，7 天後打不開。來源類型：未確認（從 bundle ID 的規則推論；沒有找到 SideStore 文件寫明換 Apple ID 的結果）。
- 新的 APP 的 application identifier 是 `<新 team ID>.<bundle ID>.<新 team ID>`。它不在舊項目的存取群組裡，所以讀不到舊的 Keychain 項目。Apple DTS：「If your app changes its App ID prefix, this list changes and you're likely to lose access to existing keychain items.」（[App ID Prefix Change and Keychain Access](https://developer.apple.com/forums/thread/706128)）。來源類型：官方文件（Apple DTS 在 Developer Forums 的文章）。
- 只有 app group 的 Keychain 存取群組不依 App ID prefix。但 app group 屬於 team（同一篇 DTS 文章）。換 Apple ID 就是換 team，所以這條路也不通。來源類型：官方文件。
- 用「Customize AppID」保留原來的 bundle ID 時，application identifier 的 team ID 還是不同。iOS 拒絕用不同 prefix 的版本覆蓋已安裝的 APP：「Upgrade's application-identifier entitlement string [....] does not match installed application's application-identifier string [....]; rejecting upgrade.」（[TN2319](https://developer.apple.com/library/archive/technotes/tn2319/_index.html)，已封存）。解法是 `previous-application-identifiers` entitlement 加上 Apple 發的特別 profile。免費帳號拿不到。所以要先刪除舊的 APP，資料跟著刪除。來源類型：官方文件（已封存）；「免費帳號拿不到特別 profile」是未確認。
- 同一個 bundle ID 能不能在 2 個 team 註冊：SideStore 的錯誤碼 3011「The bundle identifier for this app has already been registered.」的說明寫「Updated information coming soon.」（[error-codes.mdx](https://github.com/SideStore/SideStore-Docs/blob/bda94bf29c2a785a28a24b10d61127249325fa8b/docs/troubleshooting/error-codes.mdx)）。來源類型：未確認。

### 結論

- 會改變。預設的 bundle ID 是 `<原本的 bundle ID>.<team ID>`，換 Apple ID 就換 team ID。
- 新的 APP 讀不到舊的資料容器，也讀不到舊的 Keychain 項目。

## 3. Keychain 的存取群組和刪除 APP

### 事實

- APP 的存取群組清單依序是：`keychain-access-groups` entitlement、application identifier（team ID + bundle ID）、app groups。清單的第一個是預設群組。沒有 `keychain-access-groups` 時，application identifier 是預設群組（[Sharing access to keychain items among a collection of apps](https://developer.apple.com/documentation/security/sharing-access-to-keychain-items-among-a-collection-of-apps)）。Xcode 在 keychain 群組前面加上 team ID，「This ensures that your groups are specific to your development team.」來源類型：官方文件。
- SideSign 重新簽章時，把 APP 宣告的 `keychain-access-groups` 的 prefix 換成新 profile 的 team ID。APP 沒有宣告的 entitlement 會被移除，只留下 `application-identifier`、`com.apple.developer.team-identifier`、`get-task-allow`（[CodeSignerAPI.swift L95–L122](https://github.com/SideStore/SideSign/blob/752d1ef602aa792a432ffa1e71646dc1ecf7363c/Sources/CodeSigning/CodeSignerAPI.swift#L95-L122)）。來源類型：原始碼。
- 這個 repo 的假 profile 只有 `application-identifier` 和 `com.apple.developer.team-identifier`（[app/ios/make-fake-signing.sh L36–L40](https://github.com/JayWu07291/kuramai/blob/4a84b8cac13a51c18e1cf80dba8ad065470fe79e/app/ios/make-fake-signing.sh#L36-L40)）。MyGO 用 profile 的 entitlements 簽章。所以側載後的 APP 沒有 `keychain-access-groups`，預設群組是 `<team ID>.<bundle ID>.<team ID>`。來源類型：原始碼。
- MyGO 的 `Secrets` 在 iOS 存成 generic password，不指定 `kSecAttrAccessGroup`，用 `kSecAttrAccessibleAfterFirstUnlock`（[Host.swift L318–L351](https://github.com/egoist/mygo/blob/ebde9399baf2734b3361856a53f4036859973d1d/internal/mobile/ios/Sources/MyGoHost/Host.swift#L318-L351)）。所以項目放在預設群組。這個 repo 的 `app/ios/actions.go` 透過 `mygo.Secrets` 存取 Keychain。來源類型：原始碼。
- `kSecAttrAccessibleAfterFirstUnlock` 的項目「migrate to a new device when using encrypted backups」（[kSecAttrAccessibleAfterFirstUnlock](https://developer.apple.com/documentation/security/ksecattraccessibleafterfirstunlock)）。來源類型：官方文件。側載的 APP 在新裝置還原後能不能讀到：未確認。
- 刪除 APP 後，Keychain 項目實際上留在裝置上。Apple DTS 說這是「expected behaviour」，但也說：「Our keychain documentation has never specified what would happen in this case.」iOS 10.3 beta 曾經刪除這些項目，正式版改回來（[iOS autodelete Keychain items after uninstall?](https://developer.apple.com/forums/thread/36442)）。來源類型：未確認（Apple DTS 的論壇回覆；Apple 的文件沒有寫，也不保證以後不變）。
- 用同一個 Apple ID 重新安裝時，bundle ID 和 team ID 相同（見第 1 題），所以理論上讀得到留下來的項目。來源類型：未確認（依靠上一條沒有文件的行為）。
- SideStore 的「停用」（deactivate）備份 `Documents`、`Library` 和 app group 容器，不備份 Keychain（[SideBackup/BackupEngine.swift L240–L283](https://github.com/SideStore/SideStore/blob/6032424a0e56c1c319762e786099bdd9186a238b/SideBackup/BackupEngine.swift#L240-L283)）。AltStore 文件：停用時「back up all its data before removing it」，啟用時「restore all its data」（[activating-apps.md](https://github.com/altstoreio/FAQ/blob/8408480011c19aff6a3e59b4f779b43aecbaf489/altstore-world/activating-apps.md)）。文件沒有說「all its data」包不包括 Keychain。來源類型：原始碼。

### 結論

- Keychain 項目屬於 1 個存取群組。預設群組是「team ID + bundle ID」，所以 team ID 不同就讀不到。
- 刪除 APP 後，項目實際上還在，但 Apple 不保證。

## 4. iOS「卸載未使用的 App」

### 事實

- 卸載（offload）移除 APP 本身，保留文件和資料：「Offload the app. This frees up storage used by the app, but keeps its documents and data.」（[Apple Support 108429](https://support.apple.com/en-us/108429)）。來源類型：官方文件。
- SideStore 的錯誤訊息說，iOS 13.5 以後，卸載的側載 APP 仍然算在 3 個 APP 的上限裡。訊息要使用者關閉「卸載未使用的 App」，再把卸載的 APP 重新安裝或刪除（[NSError+ALTServerError.swift L348–L354](https://github.com/SideStore/SideStore/blob/6032424a0e56c1c319762e786099bdd9186a238b/Shared/Categories/NSError%2BALTServerError.swift#L348-L354)）。所以 iOS 確實會卸載側載的 APP。來源類型：原始碼。
- 卸載後，點 APP 圖示通常從 App Store 重新下載。側載的 APP 不在 App Store，這個方法不能用。來源類型：未確認（Apple 的文件只寫 App Store 的情況）。
- 用 SideStore 以相同的 bundle ID 和 team ID 重新安裝，能不能接回保留的資料：未確認。沒有找到 SideStore 的文件或原始碼寫明。
- 使用者把卸載的 APP 刪除時，資料跟著刪除（同一篇 Apple Support 文章的「Delete the app」）。來源類型：官方文件。
- AltStore PAL 2.1.1 的版本紀錄有「Fixed restoring offloaded apps」。PAL 是歐盟等地區的公證 APP 商店，不是側載，所以這條不適用。來源類型：官方文件。

### 結論

- 卸載不刪除資料容器。
- 卸載的側載 APP 佔用 3 個 APP 的名額，而且不能從 App Store 復原。
- SideStore 建議關閉「卸載未使用的 App」。

## 5. 用「檔案」APP 看 APP 的文件資料夾

### 事實

- `UIFileSharingEnabled`：「If you set this key to `YES`, your app can share files with the user. Place the files in a `Documents` folder located in the app's home directiory. The default value is `NO`.」（[UIFileSharingEnabled](https://developer.apple.com/documentation/bundleresources/information-property-list/uifilesharingenabled)）。來源類型：官方文件。
- `LSSupportsOpeningDocumentsInPlace`：「A Boolean value indicating whether the app may open the original document from a file provider, rather than a copy of the document.」（[LSSupportsOpeningDocumentsInPlace](https://developer.apple.com/documentation/bundleresources/information-property-list/lssupportsopeningdocumentsinplace)）。來源類型：官方文件。
- 2 個鍵都設定後，`Documents` 資料夾出現在「檔案」APP：「For all other apps, set both the UIFileSharingEnabled and LSSupportsOpeningDocumentsInPlace keys. After you set these keys, other apps can open and edit the contents of your `Documents` directory in place. Your files also appear in both the Files app and the document browser.」（[File Provider](https://developer.apple.com/documentation/fileprovider)）。來源類型：官方文件。
- 只有 `Documents` 資料夾會出現。`Library`（包括 `Application Support`）不會出現。MyGO 在 iOS 的 files 目錄是 `Application Support`，documents 目錄是 `Documents`（[Host.swift L57–L60](https://github.com/egoist/mygo/blob/ebde9399baf2734b3361856a53f4036859973d1d/internal/mobile/ios/Sources/MyGoHost/Host.swift#L57-L60)）。來源類型：官方文件、原始碼。
- 這些檔案仍然在 APP 的容器裡。刪除 APP 時，它們跟著刪除。要當成備份，使用者要用「檔案」APP 把檔案複製到容器以外的地方，例如 iCloud Drive。來源類型：官方文件（Apple Support 108429 的「Delete the app」）。
- 有開發者回報：`Documents` 是空的時，資料夾不出現在「檔案」APP（[Developer Forums 765329](https://developer.apple.com/forums/thread/765329)）。來源類型：未確認。
- SideStore 重新簽章時改 `CFBundleIdentifier`、URL scheme、app group 等鍵。它只移除 `DTXcode` 和 `DTXcodeBuild`，不移除這 2 個鍵（[ResignAppOperation.swift L79–L189](https://github.com/SideStore/SideStore/blob/6032424a0e56c1c319762e786099bdd9186a238b/SideStore/Core/Operations/PipelineOperations/ResignAppOperation.swift#L79-L189)）。來源類型：原始碼。

### MyGO 的 `mygo.json`

- `ios.infoPlist` 是 `map[string]any`。註解：「InfoPlist holds extra keys for the app's Info.plist, which replace MyGo's own」（[cmd/mygo/config.go L265–L268](https://github.com/egoist/mygo/blob/ebde9399baf2734b3361856a53f4036859973d1d/cmd/mygo/config.go#L265-L268)）。來源類型：原始碼。
- 建置時，MyGO 最後才合併這些鍵，不檢查鍵名：`for k, v := range dc.IOS.InfoPlist { info[k] = v // the app's own keys win }`（[cmd/mygo/ios.go L210–L212](https://github.com/egoist/mygo/blob/ebde9399baf2734b3361856a53f4036859973d1d/cmd/mygo/ios.go#L210-L212)）。所以可以設定任意的鍵，包括這 2 個。來源類型：原始碼。
- 這個 repo 的 `app/ios/mygo.json` 已經用 `ios.infoPlist` 設定 `CFBundleLocalizations`。`app/mygo-fixes.patch` 沒有改這段程式。來源類型：原始碼。
- 寫法的例子：

```json
"ios": {
  "infoPlist": {
    "UIFileSharingEnabled": true,
    "LSSupportsOpeningDocumentsInPlace": true
  }
}
```

### 結論

- 可以。2 個鍵都設定後，`Documents` 資料夾出現在「檔案」APP。
- `mygo.json` 的 `ios.infoPlist` 可以設定任意的 Info.plist 鍵。

## 未確認的項目

- 簽章過期時資料容器還在：沒有文件直接寫明，是推論。
- 換 Apple ID 後，舊的 APP 和新的 APP 同時留在手機上：從 bundle ID 的規則推論，沒有 SideStore 文件寫明。
- 免費帳號能不能拿到 `previous-application-identifiers` 的特別 profile。
- 同一個 bundle ID 能不能在 2 個 team 註冊（SideStore 的錯誤碼 3011 沒有說明）。
- 刪除 APP 後 Keychain 項目保留：只有 Apple DTS 的論壇回覆，Apple 不保證。
- 用加密備份搬到新裝置後，側載 APP 的資料和 Keychain 能不能讀到。
- 卸載的側載 APP 用 SideStore 重新安裝後，能不能接回保留的資料。
- `Documents` 是空的時，資料夾不出現在「檔案」APP。
