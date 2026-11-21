# 新 Worker 用 json() 讓 batch 失敗，D1 不放規則的限制

新 Worker（`api/`）的寫入照 #138、#165 和 #200。這份 ADR 記下實作中看不出原因的決定。

## Consequences

- batch 中的比對用 `json('guard failed')` 讓 batch 失敗。原因：SQLite 只能在 trigger 中 `RAISE`，`json()` 收到不是 JSON 的字串時丟出錯誤。
- batch 失敗後，帳本版本號一致時回 400，不回 409：
  - 目標交易的版本不同：APP 送了不是在這個帳本版本號讀到的版本。
  - 連帶交易不存在或已刪除：APP 不是依這個帳本版本號的外幣交易算的。
- 新增的目標交易用一般的 `INSERT`。原因：id 已經存在時，UNIQUE 讓整個 batch 失敗，Worker 不得默默覆蓋別的交易。
- 送出編號（#165）只記成功的送出，保留 30 天。過期的列在之後的送出中刪除。先刪除，再寫入：過期的同一個編號還在時，主鍵才不會擋下這次寫入。
- D1 每個語句最多綁 100 個參數。多列的 `INSERT` 拆成多個語句，放在同一個 batch。依 id 讀取和刪除時，ids 用 JSON 陣列綁成 1 個參數。
- D1 不設規則的 UNIQUE 或 CHECK：名稱不得重複、幣別和種類不得改，都由規則套件決定（`CODING_STANDARDS.md` 的 Migrations are additive）。
- 月彙總的唯一索引用 `ifnull` 把 NULL 當成空字串。原因：NULL 在 UNIQUE 中互不相等，同一格可以出現 2 列。
- 現金盤點的實際金額另外存成 `actual_amount`。原因：補記盤點日之前的交易後，帳上餘額會變，差額不能推回實際金額。
- 分錄的 `fx_rate` 是 × 10^8 的整數，存在 REAL 欄位（#211）。讀回時，JSON 不得變成 `29000000.0` 這類的小數。
- migration 0009 的語句複製當時的 `rebuildMonthsSql`。之後改語句時，0009 不跟著改。
