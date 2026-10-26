-- 現金盤點時輸入的錢包實際金額（外幣現金是原幣）。修改盤點時改的是它，差額由系統重算（#67）。
-- 其他交易是 NULL。舊的盤點從稽核紀錄補回：新增時記下的 actualAmount。
ALTER TABLE transactions ADD COLUMN actual_amount REAL;

UPDATE transactions
SET actual_amount = (
  SELECT json_extract(l.new_value, '$') FROM audit_log l
  WHERE l.tx_id = transactions.id AND l.field = 'actualAmount'
  ORDER BY l.id DESC LIMIT 1
)
WHERE kind = 'cash_count';
