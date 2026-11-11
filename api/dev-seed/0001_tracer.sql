-- 只給本機 `cf dev` 用的最小資料：讓 api-examples/commit-request.json 可以直接送出（帳本版本號 7，付款帳戶 cash，子類別 lunch）。
-- 不是 migration，正式和測試環境不套用。完整的種子資料和重設指令由 #168 取代這個檔案。
INSERT INTO payment_accounts (id, name, currency) VALUES ('cash', '現金', 'TWD');
INSERT INTO categories (id, name) VALUES ('food', '飲食');
INSERT INTO subcategories (id, category_id, name) VALUES ('lunch', 'food', '午餐');
UPDATE ledger SET version = 7 WHERE id = 1;
