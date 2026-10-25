-- 系統小類「匯兌損益」：外幣換回台幣時，實收台幣和那些外幣的換匯成本之間的差額記在這裡，計入月支出（#15）。
-- 換少了是正的，換多了是負的；和「未記錄的現金支出」一樣不能封存或刪除。
INSERT INTO accounts (type, parent_id, is_system, name, icon, color, sort_order)
SELECT 'expense', id, 1, '匯兌損益', 'repeat', color, 98
FROM accounts WHERE type = 'expense' AND is_group = 1 AND parent_id IS NULL AND name = '其他';
