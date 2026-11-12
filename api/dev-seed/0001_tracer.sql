-- 只給本機 `cf dev` 用的最小資料：讓 api-examples/commit-request.json 可以直接送出（帳本版本號 7，付款帳戶 cash）。
-- 子類別 lunch 由 migration 0005 的預設值寫入。
-- 不是 migration，正式和測試環境不套用。完整的種子資料和重設指令由 #168 取代這個檔案。
INSERT INTO payment_accounts (id, name, currency, is_cash, icon, sort_order) VALUES ('cash', '現金', 'TWD', 1, 'wallet', 1);
UPDATE ledger SET version = 7 WHERE id = 1;
