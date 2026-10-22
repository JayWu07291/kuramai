-- 現金帳戶只能用現金付款，銀行帳戶只能刷卡或轉帳（GLOSSARY「付款方式」）。
-- is_cash 標出哪些付款帳戶是現金帳戶。
ALTER TABLE accounts ADD COLUMN is_cash INTEGER NOT NULL DEFAULT 0;

UPDATE accounts SET is_cash = 1 WHERE type = 'asset' AND name = '現金';

-- 舊的交易都記在第一個付款帳戶（現金），付款方式補成現金。
UPDATE transactions SET payment_method = 'cash'
WHERE payment_method IS NULL AND kind = 'expense'
  AND id IN (SELECT p.tx_id FROM postings p JOIN accounts a ON a.id = p.account_id WHERE a.is_cash = 1);
