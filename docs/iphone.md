# iPhone APP 的安裝、更新、續簽和同步配對

這份說明寫給使用者。內容是 Kuramai 的 iPhone APP 怎麼首次安裝、怎麼更新、怎麼續簽、怎麼配對雲端同步，以及出問題時怎麼處理。

## 術語

- **「正式」APP**：連正式環境的 APP。主畫面的名稱是「Kuramai」。
- **「測試」APP**：連測試環境的 APP。主畫面的名稱是「Kuramai 測試」，圖示是橘色底。只放假資料。
- **source**：SideStore 的 APP 清單網址。2 個 APP 都在同一個 source。
- **續簽**：SideStore 用免費 Apple ID 重新簽章。免費簽章 7 天到期，到期後 APP 打不開。

## 共同條件

- 免費 Apple ID 同時只能裝 3 個 APP：SideStore、「正式」、「測試」。這支 iPhone 不得再側載其他 APP。
- source 的網址由使用者自行保存在私密筆記或密碼管理員（`<R2_PUBLIC_URL>/ios/source.json`，見 ADR-0018）。

## 首次安裝

已經裝好 SideStore 時，從第 4 步開始。

1. 在 Windows 用 iloader 安裝 SideStore 到 iPhone。
2. 用 iloader 的「Manage Pairing File」→「Place」，把 pairing file 放到 iPhone。
3. 在 SideStore 登入 Apple ID。登入出現 `-80045` 時，照「故障處理」的 `-80045` 修正。
4. 在 SideStore 的「Sources」分頁按「+」。
5. 貼上 source 的網址，按加入。
6. 在 source 中找到「Kuramai 測試」或「Kuramai」，按安裝。
7. 回到主畫面，打開 APP，會先進入首頁。在「設定」可以看到版本和 build 號。

重裝同一個 APP 不佔用新的 App ID。

## 更新

Agent 把「測試」APP 發布到 source，並在 PR 寫明分支和 build 號。最後發布的分支生效。每次發布的版本號都變大，例如 `0.1.32`（build 32），所以 SideStore 會顯示更新。

1. 打開 SideStore 的「My Apps」分頁。
2. 按 APP 旁邊的「Update」。
3. 打開 APP，在「設定」確認 build 號是新的號碼。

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
3. APP 核對環境（正式或測試）無誤後寫入 iOS Keychain。貼上配對碼後，無論成功、失敗或關閉表單都會清除剪貼簿內容。

解除配對：打開「設定」→「同步與備份」，按「解除配對」。解除配對只清除這台 iPhone 的同步憑證和同步游標，完整保留本機帳本。

## 用捷徑記一筆

「捷徑」APP 可以打開記帳頁，並帶入金額、品項、帳戶和付款方式。APP 打開記帳頁後，你檢查內容，再按「OK」。捷徑不會自己儲存。

1. 在「捷徑」APP 新增捷徑。
2. 加入「打開 URL」動作。
3. 填入網址。「正式」APP 用 `kuramai://new`，「測試」APP 用 `kuramai-test://new`。
4. 在網址後面加上要帶入的參數。例如：`kuramai://new?amount=120&item=拉麵&account=現金&method=cash`。

| 參數 | 內容 | 例子 |
|---|---|---|
| `kind` | `expense`（支出）或 `income`（收入）。不寫或寫其他值時是支出。 | `kind=income` |
| `amount` | 金額。只能有數字和 1 個小數點，最多 9 位數。格式不對時，金額是空的。 | `amount=120` |
| `item` | 品項。 | `item=拉麵` |
| `account` | 付款帳戶的名稱或 ID。找不到帳戶，或它是投資帳戶時，當成沒有指定帳戶：支出先找能用 `method` 的帳戶，找不到才用預設帳戶。收入和沒有寫 `method` 的支出直接用預設帳戶。預設帳戶優先用上次的帳戶。 | `account=現金` |
| `method` | 付款方式：`cash`（現金）、`card`（刷卡）、`remit`（匯款）、`epay`（電子支付）、`tap`（感應）。舊捷徑的 `transfer` 也是匯款。現金帳戶只能用現金，銀行帳戶能用刷卡、匯款、電子支付，電子票證帳戶只能用感應。指定的帳戶不能用這個付款方式時，用帳戶的第 1 種付款方式。沒有指定帳戶時，先找能用這個付款方式的帳戶，找不到才用預設帳戶。收入不記付款方式。 | `method=epay` |

## 離線時

帳本主資料存在這支 iPhone 本機。離線時可以照常檢視帳本、記帳和修改設定。

已配對雲端同步的裝置在離線時，頂欄下方會顯示「沒有網路」（有未上傳變更時附筆數），恢復連線後自動上傳。未配對的單機裝置不顯示離線提示。

## 故障處理

### 7 天簽章過期，APP 打不開

> 7 天簽章過期時，不得刪除 APP 重裝。刪除 APP 會清除本機未同步的交易。必須直接用 SideStore 重簽，才能保留本機未同步的交易。
>
> 更換 SideStore 的 Apple ID 前，必須先將本機交易同步到雲端。更換 Apple ID 會重置 APP 容器與 Keychain。未同步的交易與同步憑證會遺失。復原必須使用雲端快照與密碼管理員中的復原金鑰。

1. 連線 Wi-Fi。
2. 若有啟用其他 VPN，先中斷連線，再連線 LocalDevVPN。
3. 打開 SideStore 的「My Apps」，直接重簽這個 APP。
4. 與 LocalDevVPN 中斷連線，並恢復原本的 VPN 連線。

### APP 顯示同步警示

- 顯示「憑證已失效」（R2 `403`）時：本機帳本不受影響。按「重新配對」，用新的配對碼更新同步憑證。
- 顯示「版本分歧」時：兩端各有未同步的變更。按「處理」，在「改用雲端版本」與「以本機版本強制上傳」中二選一。
- 顯示「雲端帳本要用新版 APP 開啟」時：雲端快照的格式版本較新。按「更新」前往 SideStore 更新 APP。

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
