INSERT INTO accounts (type, is_group, name, icon, color, sort_order) VALUES
  ('income', 1, '薪水', 'briefcase', '#5f8a3a', 1),
  ('income', 1, '買賣', 'hand-coins', '#c2703d', 2),
  ('income', 1, '投資', 'trending-up', '#2f8aa3', 3),
  ('income', 1, '其他', 'ellipsis', '#8a8174', 4);

UPDATE accounts SET parent_id = (
  SELECT g.id FROM accounts g
  WHERE g.type = 'income' AND g.is_group = 1
    AND g.name = CASE accounts.name WHEN '薪資' THEN '薪水' WHEN '股利' THEN '投資' ELSE '其他' END
)
WHERE type = 'income' AND is_group = 0 AND parent_id IS NULL;
