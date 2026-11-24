# iPhone APP 的安裝、更新、續簽和登入

這份說明寫給使用者。內容是 Kuramai 的 iPhone APP 怎麼首次安裝、怎麼更新、怎麼續簽，以及出問題時怎麼處理。

## 術語

- **「正式」APP**：連正式環境的 APP。主畫面的名稱是「Kuramai」。
- **「測試」APP**：連測試環境的 APP。主畫面的名稱是「Kuramai 測試」，圖示是橘色底。只放假資料。
- **source**：SideStore 的 APP 清單網址。2 個 APP 都在同一個 source。
- **續簽**：SideStore 用免費 Apple ID 重新簽章。免費簽章 7 天到期，到期後 APP 打不開。

## 共同條件

- 免費 Apple ID 同時只能裝 3 個 APP：SideStore、「正式」、「測試」。這支 iPhone 不得再側載其他 APP。
- 需要第 4 個 APP 時，必須先刪除「測試」。
- source 的網址：`https://pub-8ba43eb309f84ae8b75adc02b8998272.r2.dev/ios/source.json`

## 首次安裝

已經裝好 SideStore 時，從第 4 步開始。

1. 在 Windows 用 iloader 安裝 SideStore 到 iPhone。
2. 用 iloader 的「Manage Pairing File」→「Place」，把 pairing file 放到 iPhone。
3. 在 SideStore 登入 Apple ID。登入出現 `-80045` 時，照「故障處理」的 `-80045` 修正。
4. 在 SideStore 的「Sources」分頁按「+」。
5. 貼上 source 的網址，按加入。
6. 在 source 中找到「Kuramai 測試」或「Kuramai」，按安裝。
7. 回到主畫面，打開 APP。畫面顯示版本和 build 號。

2026-11-20 使用者照這些步驟加入 source，安裝成功（#232）。

重裝同一個 APP 不佔用新的 App ID（使用者在 SideStore 的「View App IDs」確認，#232）。

## 更新

1. 打開 SideStore 的「My Apps」分頁。
2. 有新版時，APP 旁邊出現「Update」。按「Update」。
3. 打開 APP，確認畫面上的 build 號是新的號碼。

Agent 在 PR 寫明「測試」APP 的分支和 build 號。最後建置的分支生效。

「測試」APP 每次建置的版本號都不同，例如 `0.1.3`（build 3）。SideStore 只在版本號變大時顯示更新。

SideStore 沒有顯示更新時：

1. 在瀏覽器打開 PR 寫的 `.ipa` 網址。
2. 下載完成後，按分享，選 SideStore。
3. SideStore 安裝這個 `.ipa`。

## 續簽的捷徑

「捷徑」的個人自動化在每週一和週四 21:00 執行。新的 APP 不用另外設定。

1. 與 Cloudflare One 中斷連線。
2. 連線 LocalDevVPN。
3. 執行 SideStore 的「Refresh All Apps」。
4. 與 LocalDevVPN 中斷連線。
5. 連線 Cloudflare One。

續簽需要 Wi-Fi。不需要電腦。

> 捷徑執行失敗時，必須在當天手動續簽。週四那次失敗時，下週一的執行剛好在到期日，沒有餘裕。

## 登入

第一次打開 APP 時，APP 顯示「用瀏覽器登入」。

1. 按「用瀏覽器登入」。瀏覽器打開 Cloudflare Access 的登入頁。
2. 用你的帳號登入。
3. 瀏覽器問要不要在 APP 中打開時，按「打開」。APP 顯示首頁。

關掉 APP 再打開時，不用再登入。

登出：打開「設定」，按「登出」。下次打開 APP 時，必須再登入。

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

APP 把讀過的月份和帳戶存在這支 iPhone。離線時，APP 顯示上次讀取的內容。恢復連線時，APP 自動重讀。沒有讀過的月份顯示「—」。

畫面的內容不對時，打開「設定」，按「清除快取」。這個動作不刪除帳本的資料。登出時，APP 也清除快取。

## 故障處理

### APP 顯示「需要重新登入」

登入已過期。按「用瀏覽器登入」，再登入 1 次。

### 捷徑失敗

1. 連線 Wi-Fi。
2. 與 Cloudflare One 中斷連線，連線 LocalDevVPN。
3. 打開 SideStore 的「My Apps」，按「Refresh All」。
4. 與 LocalDevVPN 中斷連線，連線 Cloudflare One。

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

## 來源

- #133：SideStore 的安裝、`-80045`、pairing file。
- #142：續簽的捷徑。
- #144、#229：建置、source、APP 名稱。
- #232：source 的網址，第一次經 source 安裝和更新的結果。
