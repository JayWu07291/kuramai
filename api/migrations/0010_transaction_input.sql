-- 交易的輸入存成交易列的 JSON（ADR-0013，#206）。
-- input：使用者記的內容（交易種類和完整的 Entry），JSON 物件的字串。這個欄位加入前存的交易是 NULL，不回填。
-- pending_fill：「待補算」，交易需要市場匯率、輸入裡沒有時是 1。由 Go 規則套件寫入，GET /api/estimate-transactions 照它篩選。
ALTER TABLE transactions ADD COLUMN input TEXT;
ALTER TABLE transactions ADD COLUMN pending_fill INTEGER NOT NULL DEFAULT 0;
