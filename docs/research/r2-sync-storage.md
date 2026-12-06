# R2 當私有同步儲存的事實

- 問題：[#398](https://github.com/JayWu07291/kuramai/issues/398)。地圖：[#396](https://github.com/JayWu07291/kuramai/issues/396) 的 C 段和 D 段。
- 查證日期：2026-12-06。
- 來源：Cloudflare 官方文件（developers.cloudflare.com）、AWS 官方文件、Go 模組的原始碼。沒有呼叫任何 Cloudflare 帳號的 API。
- 範圍：只整理事實。不決定同步的做法。
- 來源類型：「官方文件」= 原文有寫。「實測」= 在本機編譯驗證。「推論」= 由多份文件推得，原文沒有直接寫。「未確認」= 找不到原文。

## 1. 免費額度和操作分類

來源：[R2 Pricing](https://developers.cloudflare.com/r2/pricing/)（官方文件，頁面更新日 2026-10-30）

免費額度（每月，只適用 Standard storage）：

| 項目 | 免費額度 |
| --- | --- |
| 儲存量 | 10 GB-month / 月 |
| Class A 操作 | 1,000,000 次 / 月 |
| Class B 操作 | 10,000,000 次 / 月 |
| Egress | 免費（經 S3 API、Workers API、`r2.dev`） |

- 原文：「The free tier only applies to Standard storage, and does not apply to Infrequent Access storage.」
- 超出後的價格（Standard）：Class A 每百萬次 $4.50；Class B 每百萬次 $0.36。

操作分類：

| 操作 | 分類 | 依據 |
| --- | --- | --- |
| `PutObject` | Class A | 官方文件，列在 Class A |
| `GetObject` | Class B | 官方文件，列在 Class B |
| `HeadObject` | Class B | 官方文件，列在 Class B |
| `DeleteObject` | 免費 | 官方文件，列在 Free operations |
| `ListObjectsV2` | Class A | 官方文件列的是 `ListObjects`，沒有分開寫 `ListObjectsV2`。V2 也算 Class A 是推論 |

其他計費規則（官方文件，FAQ）：

- 驗證或授權失敗的請求不計費：401、`SignatureDoesNotMatch` 等 403、`AccessDenied` 403。
- `PutObject` 因條件標頭回 `412 PreconditionFailed`，仍算 1 次 Class A。
- `PutObject` 因 `Content-MD5` 不符回 `400 BadDigest`，仍算 1 次 Class A。

## 2. API token 的範圍和權限

來源：[R2 Authentication](https://developers.cloudflare.com/r2/api/tokens/)、[Temporary credentials](https://developers.cloudflare.com/r2/api/s3/temporary-credentials/)、[Temporary Credentials API](https://developers.cloudflare.com/api/resources/r2/subresources/temporary_credentials/methods/create/)（官方文件）

長期 token 的 4 個權限：

| 權限 | 原文說明 | 能不能限 bucket |
| --- | --- | --- |
| Admin Read & Write | create, list, and delete buckets, edit bucket configuration, read, write, and list objects, ... data catalog | 不能，整個帳號 |
| Admin Read only | list buckets and view bucket configuration, read and list objects, ... | 不能，整個帳號 |
| Object Read & Write | read, write, and list objects in specific buckets | 能 |
| Object Read only | read and list objects in specific buckets | 能 |

- 限 bucket：建立 token 時，只有 Object Read & Write 和 Object Read 可以選「a set of buckets」。1 個 bucket 也可以（官方文件）。
- API 建立 token 時，bucket 資源的格式是 `com.cloudflare.edge.r2.bucket.<ACCOUNT_ID>_<JURISDICTION>_<BUCKET_NAME>`（官方文件）。
- Object 權限只能用在 S3 相容 API，不能用在 Cloudflare REST API（官方文件）。
- token 分 Account API token 和 User API token。Account token 在手動撤銷或到期前都有效。User token 在使用者被移出帳號時失效（官方文件）。
- 建立 token 時可以設定到期日（[Create via API](https://developers.cloudflare.com/fundamentals/api/how-to/create-via-api/) 的 `not_before`、`expires_on`，官方文件）。

「可以寫入，但不能刪除和覆寫」：

- 長期 token 沒有這個權限等級。4 個等級裡，寫入只有 Read & Write 一種（官方文件）。
- tokens 頁面沒有分開寫「刪除」。Temporary credentials 頁面把 `DeleteObject`、`DeleteObjects` 和 `PutObject`、`CopyObject` 一起列在「Write」類（官方文件）。所以 Object Read & Write 包含刪除是推論，原文沒有逐字寫。
- Temporary credentials 可以用 `actions` 列出允許的 S3 操作。例如只給 `PutObject`、`GetObject`、`HeadObject`、`ListObjectsV2`，不給 `DeleteObject`（官方文件）。
- 這樣仍然不能防止覆寫。沒有條件標頭的 `PutObject` 會覆寫既有物件（官方文件，Conditional operations：「A write without conditional headers always overwrites any existing object at the key.」）。文件沒有「只能建立、不能覆寫」的 action 或強制條件標頭的設定。
- Temporary credentials 綁 1 個 bucket，可以再限 prefix 或物件 key。權限不能超過上層 token。TTL 最長 604,800 秒（7 天）（官方文件）。
- 文件寫：本機簽發 temporary credentials 要用上層 token 的 secret。原文：「Never ship your parent secret access key to a client.」（官方文件）
- `actions` 的支援狀態，兩份文件不一致：Temporary credentials 指南寫「目前只有本機簽發支援」；API reference 已經列出 `actions` 欄位。以實際呼叫為準（未確認）。
- 能防止刪除和覆寫的是 bucket lock（見第 4 題），不是 token 權限。

## 3. `PutObject` 的條件寫入

來源：[Conditional operations](https://developers.cloudflare.com/r2/api/s3/conditional-operations/)、[S3 API compatibility](https://developers.cloudflare.com/r2/api/s3/api/)、[Consistency model](https://developers.cloudflare.com/r2/reference/consistency/#conditional-writes)（官方文件）

- `PutObject` 支援 `If-Match`、`If-None-Match`、`If-Modified-Since`、`If-Unmodified-Since`。
- `If-Match`：目前的 ETag 符合時才寫入。key 不存在時失敗。用強比對，弱 ETag（`W/"..."`）永遠不符合。
- `If-None-Match`：目前的 ETag 都不符合時才寫入。`*` 符合任何物件。key 不存在時成功。用弱比對。
- 條件在寫入提交的同一刻原子地判斷，不用舊的快照。
- 同一個 key 的競爭條件寫入會排成先後。多個客戶端同時對不存在的 key 送 `If-None-Match: *`，該物件存在期間最多 1 個成功。
- 條件失敗時回 `412`，內容：

```xml
<Error>
  <Code>PreconditionFailed</Code>
  <Message>At least one of the pre-conditions you specified did not hold.</Message>
</Error>
```

- 例外：bucket lock 保護既有物件時，回 `409 ObjectLockedByBucketPolicy`，不回 `412`。lock 的檢查在條件檢查之前。
- 失敗的 `412` 仍算 1 次 Class A（見第 1 題）。
- 逾時或斷線時，寫入可能已經提交。這時 `HeadObject` 回 `404` 不能證明寫入失敗。文件建議：寫入時加 `x-amz-meta-write-id: <UUID>`，再用同樣的 `If-None-Match: *` 重試，然後比對 metadata。
- 分段上傳：要在 `CompleteMultipartUpload` 送條件標頭。只在 `CreateMultipartUpload` 送的條件，完成時不會再判斷。
- 同一個 key 的並行寫入上限是每秒 1 次，超過回 `429`（[Limits](https://developers.cloudflare.com/r2/platform/limits/)，官方文件）。
- R2 的 S3 API 不支援 S3 Object Lock 的標頭（`x-amz-object-lock-*`）（官方文件，S3 API compatibility）。

## 4. Bucket lock

來源：[Bucket locks](https://developers.cloudflare.com/r2/buckets/bucket-locks/)（官方文件）

- 能讓物件在 N 天內不能刪除和覆寫。原文：「Bucket locks prevent the deletion and overwriting of objects in an R2 bucket for a specified period — or indefinitely.」
- 3 種保留方式：固定天數（API 用 `Age` 和 `maxAgeSeconds`）、到某個日期、無限期（`Indefinite`）。
- 每條規則依 prefix 選物件。沒有 prefix 的規則套用到整個 bucket。
- 1 個 bucket 最多 1,000 條規則。
- 多條規則套到同一個物件時，用最長的保留期。
- 保護既有的物件，也保護規則啟用後新建的物件。
- 不阻擋建立新物件。原文：「They do not prevent new object creation.」
- 規則生效後，阻擋覆寫、刪除、完成更早開始的分段上傳、生命週期規則的刪除。
- 被阻擋的單一物件請求回 `409 ObjectLockedByBucketPolicy`。`DeleteObjects` 回 `200`，在回應內容裡逐 key 回報這個錯誤。
- bucket lock 優先於生命週期規則。
- 有任何 lock 規則時，不能清空 bucket。
- 設定和刪除規則：dashboard、Wrangler（`r2 bucket lock add/remove/set`）、Cloudflare REST API。用 API 時，token 要有「編輯 bucket 設定」的權限。
- 規則可以刪除。刪除規則後，保護也消失（官方文件寫了刪除的步驟）。
- R2 的 S3 API 不支援 `GetObjectLockConfiguration` 和 `PutObjectLockConfiguration`（[S3 API compatibility](https://developers.cloudflare.com/r2/api/s3/api/)，官方文件）。
- 推論：「編輯 bucket 設定」只在 Admin Read & Write 裡。Object 權限只能用 S3 API，而 S3 API 沒有 lock 的操作。所以只有 Object 權限的 token 不能刪除 lock 規則。原文沒有逐字寫這一點。
- 費用：[Pricing](https://developers.cloudflare.com/r2/pricing/) 只列儲存量和操作的費用，沒有列 bucket lock 的費用。bucket lock 頁面也沒有寫費用。「免費」未確認：沒有原文直接說它免費。
- 被保留的物件仍算儲存量，因為儲存量依存放的資料計費。這是推論。

## 5. 撤銷 token

來源：[R2 Authentication](https://developers.cloudflare.com/r2/api/tokens/)、[Roll tokens](https://developers.cloudflare.com/fundamentals/api/how-to/roll-token/)、[Delete user token API](https://developers.cloudflare.com/api/resources/user/subresources/tokens/methods/delete/)、[Delete account token API](https://developers.cloudflare.com/api/resources/accounts/subresources/tokens/methods/delete/)、[Temporary credentials](https://developers.cloudflare.com/r2/api/s3/temporary-credentials/)

- R2 token 在 dashboard 的位置：R2 object storage → Overview → Account Details → API Tokens 旁的 Manage（官方文件）。
- R2 的 S3 憑證來自 Cloudflare API token：Access Key ID = token 的 `id`；Secret Access Key = token `value` 的 SHA-256（官方文件）。
- 撤銷的方法有 2 種：刪除 token（Delete token API，官方文件），或 roll token。
- Roll：原文「Rolling your API token into a new one will invalidate the previous token, but the access and permissions will be the same as the previous API token.」步驟：API Tokens → 該 token 的 3 點選單 → Roll → Confirm（官方文件）。
- 推論：roll 會換掉 token 的 `value`，所以 S3 的 Secret Access Key 也會換。R2 頁面沒有逐字寫 roll 對 S3 憑證的影響。
- R2 頁面沒有寫 dashboard 上「刪除 R2 token」的逐步操作（未確認）。
- 生效時間：長期 token 被刪除或 roll 後多久失效，文件沒有寫（未確認）。
- 只有 temporary credentials 有寫時間：上層 token 被撤銷時，衍生的 temporary credentials「stop working immediately」（官方文件）。
- 換 token 時既有物件受不受影響：文件沒有直接寫（未確認）。文件裡物件屬於 bucket，token 只是存取憑證；刪除 token 的文件沒有提到刪除物件。說「不受影響」是推論。

## 6. 大小和數量上限

來源：[Limits](https://developers.cloudflare.com/r2/platform/limits/)（官方文件）

| 項目 | 上限 |
| --- | --- |
| 單一物件 | 5 TiB 減 5 GiB = 4.995 TiB |
| 單次上傳（`PutObject`） | 5 GiB 減 5 MiB = 4.995 GiB |
| 分段上傳 | 4.995 TiB，最多 10,000 段 |
| bucket 的物件數 | 無上限 |
| bucket 的儲存量 | 無上限 |
| 物件 key 長度 | 1,024 bytes |
| 物件 metadata | 8,192 bytes |
| 同一個 key 的並行寫入 | 每秒 1 次，超過回 `429` |
| 每個帳號的 bucket 數 | 無上限，預設 100,000；超過的每個 $0.10 / 月 |

## 7. Pure Go 的 S3 客戶端

來源：[AWS SigV4 for S3](https://docs.aws.amazon.com/AmazonS3/latest/API/sig-v4-authenticating-requests.html)、[aws-sdk-go-v2](https://github.com/aws/aws-sdk-go-v2)、[minio-go](https://github.com/minio/minio-go)、[R2 的 aws-sdk-go 範例](https://developers.cloudflare.com/r2/examples/aws/aws-sdk-go/)、本機實測

實測方法：Go 1.27.3。1 個 module 裡放 3 個 package：aws-sdk-go-v2（`service/s3` v1.117.1、`credentials` v1.21.7、`aws` v1.49.0）、minio-go v7.4.1、只用標準庫做 HMAC-SHA256 的 SigV4 骨架。然後執行 `GOOS=ios GOARCH=arm64 CGO_ENABLED=0 go build ./...`，並用 `go list -deps -f '{{.CgoFiles}}'` 檢查 cgo 檔案。

| 項目 | 自己寫 SigV4 | aws-sdk-go-v2 | minio-go v7 |
| --- | --- | --- | --- |
| `GOOS=ios GOARCH=arm64 CGO_ENABLED=0` 編譯 | 成功（實測） | 成功（實測） | 成功（實測） |
| 相依的 package 有 cgo 檔案 | 無（實測） | 無（實測） | 無（實測，`CGO_ENABLED=1` 也無） |
| 標準庫以外的 module 數 | 0 | 12（全是 `aws-sdk-go-v2/*` 和 `aws/smithy-go`）（實測） | 19（`klauspost/*`、`golang.org/x/*`、`tinylib/msgp`、`go.yaml.in/yaml/v3`、`gopkg.in/ini.v1` 等）（實測） |
| `go.mod` 的最低 Go 版本 | 不適用 | `go 1.24`（原始碼） | `go 1.26.0`（原始碼） |
| `PutObject` 的條件寫入 | 自己加標頭 | `PutObjectInput.IfMatch`、`IfNoneMatch` 欄位（原始碼） | `PutObjectOptions.SetMatchETag`、`SetMatchETagExcept`（原始碼） |
| Cloudflare 官方範例 | 無 | 有（R2 的 aws-sdk-go 範例，用 v2） | 找不到（R2 文件搜尋沒有 minio-go 範例） |
| R2 的 region | `auto`（R2 範例的設定） | `auto`（R2 範例） | 實測只編譯，沒有連線 |

- SigV4 的定義在 AWS 文件：canonical request → string to sign → 用 HMAC-SHA256 衍生簽章金鑰。需要的演算法都在 Go 標準庫（`crypto/hmac`、`crypto/sha256`）（官方文件 + 實測）。
- R2 的範例程式設定 `region: "auto"`，註解寫「Required by SDK but not used by R2」（官方文件）。
- 只編譯 package，沒有連結成 iOS 的執行檔，也沒有在 iPhone 上執行。連到 R2 的行為未確認：例如新版 aws-sdk-go-v2 預設送的 checksum 標頭，R2 是否全部接受。
- `CGO_ENABLED=0` 能編譯 package。iOS APP 的最後連結由 MyGO 的建置流程負責，那一步要不要 cgo 不在這題的範圍。

## 未確認清單

1. `ListObjectsV2` 的計費分類：Pricing 只列 `ListObjects`。
2. 長期 R2 token 被刪除或 roll 後的生效時間。
3. dashboard 上刪除 R2 token 的逐步操作（R2 頁面沒寫）。
4. 換 token 時既有物件不受影響：沒有原文直接說。
5. bucket lock 是否免費：Pricing 沒有列費用，也沒有寫免費。
6. Temporary credentials 的 `actions` 能不能用 API 簽發：指南和 API reference 不一致。
7. 兩個 Go 客戶端實際連到 R2 的相容性：只做了編譯。
