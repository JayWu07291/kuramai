-- 收入也分大類，固定為薪水、買賣、投資、其他（#30）。大類是 is_group = 1、parent_id 為空的 income 列。
INSERT INTO accounts (type, is_group, name, icon, color, sort_order) VALUES
  ('income', 1, '薪水', 'briefcase', '#5f8a3a', 1),
  ('income', 1, '買賣', 'hand-coins', '#c2703d', 2),
  ('income', 1, '投資', 'trending-up', '#2f8aa3', 3),
  ('income', 1, '其他', 'ellipsis', '#8a8174', 4);

-- 現有的收入小類搬到對應的大類；沒有對應的（獎學金、家人給、其他，以及使用者改過名的）都放其他。
-- 交易和月份彙總都記在小類上，所以舊交易和彙總不變。
UPDATE accounts SET parent_id = (
  SELECT g.id FROM accounts g
  WHERE g.type = 'income' AND g.is_group = 1
    AND g.name = CASE accounts.name WHEN '薪資' THEN '薪水' WHEN '股利' THEN '投資' ELSE '其他' END
)
WHERE type = 'income' AND is_group = 0 AND parent_id IS NULL;
