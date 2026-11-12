-- 店家（#161，GLOSSARY「店家」）：支出或收入發生的地方。交易可以不填店家；轉帳和兌換沒有店家，由 Go 規則套件擋下。
-- 店家沒有自己的版本：送出時依 id upsert，後送出的覆蓋前面的（#149）。名稱不能重複是規則，這裡不設 UNIQUE（見 0001）。
-- last_ 開頭的欄位是自動帶入的偏好：上次在這家店記的交易的子類別、付款帳戶和品項，還沒記過時是 NULL。
-- 偏好由 Go 規則套件依送出的交易算出，隨同一次送出寫入。
CREATE TABLE merchants (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  last_subcategory_id TEXT REFERENCES subcategories(id),
  last_payment_account_id TEXT REFERENCES payment_accounts(id),
  last_item TEXT
);

-- 從簡單記帳匯入的舊交易沒有店家，維持 NULL。
ALTER TABLE transactions ADD COLUMN merchant_id TEXT REFERENCES merchants(id);
