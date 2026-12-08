# iPhone APP 的安裝、更新、續簽和同步配對

這份說明寫給使用者。內容是 Kuramai 的 iPhone APP 怎麼首次安裝、怎麼更新、怎麼續簽、怎麼配對雲端同步，以及出問題時怎麼處理。

## 術語

- **「正式」APP**：連正式環境的 APP。主畫面的名稱是「Kuramai」。
- **「測試」APP**：連測試環境的 APP。主畫面的名稱是「Kuramai 測試」，圖示是橘色底。只放假資料。
- **source**：SideStore 的 APP 清單網址。2 個 APP 都在同一個 source。
- **續簽**：SideStore 用免費 Apple ID 重新簽章。免費簽章 7 天到期，到期後 APP 打不開。

## 共同條件

- 免費 Apple ID 同時只能裝 3 個 APP：SideStore、「正式」、「測試」。這支 iPhone 不得再側載其他 APP。
- 需要第 4 個 APP 時，必須先刪除「測試」。
- source 的網址由使用者自行保存在私密筆記或密碼管理員（`<R2_PUBLIC_URL>/ios/source.json`，見 ADR-0036）。

## 首次安裝

已經裝好 SideStore 時，從第 4 步開始。

1. 在 Windows 用 iloader 安裝 SideStore 到 iPhone。
2. 用 iloader 的「Manage Pairing File」→「Place」，把 pairing file 放到 iPhone。
3. 在 SideStore 登入 Apple ID。登入出現 `-80045` 時，照「故障處理」的 `-80045` 修正。
4. 在 SideStore 的「Sources」分頁按「+」。
5. 貼上 source 的網址，按加入。
6. 在 source 中找到「Kuramai 測試」或「Kuramai」，按安裝。
7. 回到主畫面，打開 APP。畫面顯示版本和 build 號。

重裝同一個 APP 不佔用新的 App ID。

## 更新

1. 打開 SideStore 的「My Apps」分頁。
2. 有新版時，APP 旁邊出現「Update」。按「Update」。
3. 打開 APP，確認畫面上的 build 號是新的號碼。

Agent 在 PR 寫明「測試」APP 的分支和 build 號。最後建置的分支生效。

「測試」APP 每次建置的版本號都不同，例如 `0.1.3`（build 3）。SideStore 只在版本號變大時顯示更新。

SideStore 沒有顯示更新時：

1. 在瀏覽器打開對應版本的 `.ipa` 網址。
2. 下載完成後，按分享，選 SideStore。
3. SideStore 安裝這個 `.ipa`。

## 續簽的捷徑

在 iPhone 的「捷徑」設定個人自動化，每週固定排程執行 2 次（間隔不超過 4 天）。新的 APP 不用另外設定。

1. 若有啟用其他 VPN，先中斷連線。
2. 連線 LocalDevVPN。
3. 執行 SideStore 的「Refresh All Apps」。
4. 與 LocalDevVPN 中斷連線。
5. 若原本有使用其他 VPN，重新連線。

續簽需要 Wi-Fi。不需要電腦。

> 捷徑執行失敗時，必須在當天手動續簽，避免超過 7 天簽章期限。

## 同步配對與解除配對

安裝後打開 APP 即可直接在本機記帳，不需先登入。要啟用多裝置同步與雲端備份時，於 PC CLI 產生配對碼再配對。

1. 打開「設定」→「同步與備份」。
2. 按「掃描 QR code 配對」掃描 PC CLI 顯示的 QR code，或按「從剪貼簿貼上配對碼」貼上配對碼。
3. APP 核對環境（正式或測試）無誤後寫入 iOS Keychain，並清除剪貼簿內容。

解除配對：打開「設定」→「同步與備份」，按「解除配對」。解除配對只清除這台 iPhone 的同步憑證，完整保留本機帳本。

## 用捷徑記一筆

「捷徑」APP 可以打開記帳頁，並帶入金額、品項、帳戶和付款方式。APP 打開記帳頁後，你檢查內容，再按「儲存」。捷徑不會自己儲存。

1. 在「捷徑」APP 新增捷徑。
2. 加入「打開 URL」動作。
3. 填入網址。「正式」APP 用 `kuramai://new`，「測試」APP 用 `kuramai-test://new`。
4. 在網址後面加上要帶入的參數。例如：`kuramai://new?amount=120&item=拉麵&account=現金&method=cash`。

| 參數 | 內容 | 例子 |
|---|---|---|
| `kind` | `expense`（支出）或 `income`（收入）。不寫或寫其他值時是支出。 | `kind=income` |
| `amount` | 金額。只能有數字和 1 個小數點，最多 9 位數。格式不對時，金額是空的。 | `amount=120` |
| `item` | 品項。 | `item=拉麵` |
| `account` | 付款帳戶的名稱或 ID。找不到時，用上次的帳戶。 | `account=現金` |
| `method` | 付款方式：`cash`（現金）、`card`（刷卡）、`transfer`（轉帳）、`epay`（電子支付）。 | `method=epay` |

## 離線時

帳本主資料存在這支 iPhone 本機。離線時可以照常檢視帳本、記帳和修改設定。

已配對雲端同步的裝置在離線時，頂欄下方會顯示「沒有網路」（有未上傳變更時附筆數），恢復連線後自動上傳。未配對的單機裝置不顯示離線提示。

## 故障處理

### APP 顯示「憑證已失效」或「版本分歧」

- 顯示「憑證已失效」（R2 `403`）時：本機帳本不受影響。按「重新配對」，用新的配對碼更新同步憑證。
- 顯示「版本分歧」時：兩端各有未同步的變更。按「處理」，在「改用雲端版本」與「以本機版本強制上傳」中二選一。

### 捷徑失敗

1. 連線 Wi-Fi。
2. 若有啟用其他 VPN，先中斷連線，再連線 LocalDevVPN。
3. 打開 SideStore 的「My Apps」，按「Refresh All」。
4. 與 LocalDevVPN 中斷連線，並恢復原本的 VPN 連線。

### iOS 更新後，SideStore 不能續簽

SideStore 顯示「could not determine this device's UUID」時，pairing file 不見了。

1. 在 Windows 打開 iloader。
2. 用「Manage Pairing File」→「Place」，重新放 pairing file。
3. 回到 SideStore，按「Refresh All」。

> 不得在 iloader 按「Delete Stored Pairing」。按了之後，必須重新放 pairing file。

### Apple ID 登入出現 `-80045`

照 SideStore#1675 修改 Anisette 設定：

1. 關閉「On-Device Anisette」。
2. Anisette 伺服器選「SideStore (New)」。
3. 關閉「Auto Rotation」。
4. 按「Fetch」，再按「Save as Overrides」。
5. 按「Reset adi.pb」。
6. 重新登入 Apple ID。

### APP 安裝失敗，說名稱不合法

APP 的英文名稱必須是 ASCII。這是建置的問題，不是 iPhone 的問題。把錯誤截圖給 Agent。
