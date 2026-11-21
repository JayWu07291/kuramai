ALTER TABLE transactions ADD COLUMN actual_amount REAL;

UPDATE transactions
SET actual_amount = (
  SELECT json_extract(l.new_value, '$') FROM audit_log l
  WHERE l.tx_id = transactions.id AND l.field = 'actualAmount'
  ORDER BY l.id DESC LIMIT 1
)
WHERE kind = 'cash_count';
