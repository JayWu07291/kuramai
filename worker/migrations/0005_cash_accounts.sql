ALTER TABLE accounts ADD COLUMN is_cash INTEGER NOT NULL DEFAULT 0;

UPDATE accounts SET is_cash = 1 WHERE type = 'asset' AND name = '現金';

UPDATE transactions SET payment_method = 'cash'
WHERE payment_method IS NULL AND kind = 'expense'
  AND id IN (SELECT p.tx_id FROM postings p JOIN accounts a ON a.id = p.account_id WHERE a.is_cash = 1);
