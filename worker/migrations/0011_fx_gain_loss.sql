INSERT INTO accounts (type, parent_id, is_system, name, icon, color, sort_order)
SELECT 'expense', id, 1, '匯兌損益', 'repeat', color, 98
FROM accounts WHERE type = 'expense' AND is_group = 1 AND parent_id IS NULL AND name = '其他';
