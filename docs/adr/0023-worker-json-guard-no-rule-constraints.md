---
status: superseded by ADR-0037, ADR-0038
---

> 本決定已由 ADR-0037 與 ADR-0038 取代；保留條款（新增交易使用一般 `INSERT` 不覆蓋、盤點實際金額另存 `actual_amount`）已搬遷至 ADR-0038。

# Worker 用 json() 讓 batch 失敗，D1 不放規則的限制

Worker（`api/`）在 batch 中比對不符時，用 `json('guard failed')` 讓整個 batch 失敗：SQLite 只能在 trigger 中 `RAISE`，`json()` 收到不是 JSON 的字串時丟出錯誤。D1 不設規則的 UNIQUE 或 CHECK：名稱不得重複、幣別和種類不得改，都由規則套件決定（`CODING_STANDARDS.md` 的 Migrations are additive）。寫入的其他做法照 #138、#165 和 #200。

## Consequences

- batch 失敗後，帳本版本號一致時回 400，不回 409：
  - 目標交易的版本不同：APP 送了不是在這個帳本版本號讀到的版本。
  - 連帶交易不存在或已刪除：APP 不是依這個帳本版本號的交易算的。
- 新增的目標交易用一般的 `INSERT`。原因：id 已經存在時，UNIQUE 讓整個 batch 失敗，Worker 不得默默覆蓋別的交易。
- 過期的送出編號在之後的送出中刪除。先刪除，再寫入：過期的同一個編號還在時，主鍵才不會擋下這次寫入。
- 依 id 讀取和刪除時，ids 用 JSON 陣列綁成 1 個參數，不受每個語句 100 個參數的限制（#165）。
- 月彙總的唯一索引用 `ifnull` 把 NULL 當成空字串。原因：NULL 在 UNIQUE 中互不相等，同一格可以出現 2 列。
- 盤點的實際金額另外存成 `actual_amount`。原因：補記盤點日之前的交易後，帳上餘額會變，差額不能推回實際金額。
- 分錄的 `fx_rate` 是 float64，存在 REAL 欄位（ADR-0030）。讀回的值和送出的相同。
- migration 0009 的語句複製當時的 `rebuildMonthsSql`。之後改語句時，0009 不跟著改。
