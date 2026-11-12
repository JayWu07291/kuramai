-- 現金盤點（#164，GLOSSARY「現金盤點」）：盤點時輸入的錢包實際金額，幣別是帳戶的幣別，外幣是百分之一單位。
-- 其他交易是 NULL。差額不能從分錄推回實際金額：之後補記盤點日之前的交易，帳上餘額會變，實際金額不變。
-- 修改盤點時，Go 規則套件用它還原稽核紀錄的舊值。
ALTER TABLE transactions ADD COLUMN actual_amount INTEGER;
