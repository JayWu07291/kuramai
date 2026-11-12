-- 新帳本的預設值（#160）：13 個主類別和它們的子類別，包含 2 個系統子類別，和預設標籤「非必要」。
-- 名稱、圖示、順序沿用舊 Worker 的 worker/migrations 0001、0008、0011（收入子類別搬到主類別後重新編號，先後不變），顏色是 0002 的帳本紙大地色。
-- 這個檔案只有 INSERT：api/test/ledger.ts 重設帳本時重新執行它。
-- id 固定：兌換（#162）和現金盤點（#164）的規則會直接用系統子類別的 id（fx-gain-loss、unrecorded-cash）。

INSERT INTO categories (id, kind, name, icon, color, sort_order) VALUES
  ('food', 'expense', '飲食', 'utensils', '#c2703d', 1),
  ('shopping', 'expense', '消費', 'shopping-bag', '#b5577a', 2),
  ('entertainment', 'expense', '娛樂', 'gamepad-2', '#7a5ea8', 3),
  ('transport', 'expense', '交通', 'train-front', '#3f6fa3', 4),
  ('living', 'expense', '生活', 'house', '#3e8c84', 5),
  ('learning', 'expense', '學習', 'book-open', '#5f8a3a', 6),
  ('health', 'expense', '健康', 'heart-pulse', '#b3412e', 7),
  ('digital', 'expense', '數位', 'smartphone', '#2f8aa3', 8),
  ('other', 'expense', '其他', 'ellipsis', '#8a8174', 9),
  ('pay', 'income', '薪水', 'briefcase', '#5f8a3a', 1),
  ('trade', 'income', '買賣', 'hand-coins', '#c2703d', 2),
  ('investment', 'income', '投資', 'trending-up', '#2f8aa3', 3),
  ('other-income', 'income', '其他', 'ellipsis', '#8a8174', 4);

-- 支出子類別的顏色和主類別相同。系統子類別排在其他的最後。
INSERT INTO subcategories (id, category_id, name, icon, color, sort_order, is_system) VALUES
  ('breakfast', 'food', '早餐', 'egg-fried', '#c2703d', 1, 0),
  ('lunch', 'food', '午餐', 'utensils', '#c2703d', 2, 0),
  ('dinner', 'food', '晚餐', 'soup', '#c2703d', 3, 0),
  ('late-night', 'food', '宵夜', 'moon', '#c2703d', 4, 0),
  ('drinks', 'food', '飲料', 'cup-soda', '#c2703d', 5, 0),
  ('snacks', 'food', '零食', 'cookie', '#c2703d', 6, 0),
  ('daily-goods', 'shopping', '日用品', 'shopping-basket', '#b5577a', 1, 0),
  ('clothing', 'shopping', '衣物', 'shirt', '#b5577a', 2, 0),
  ('electronics', 'shopping', '3C', 'laptop', '#b5577a', 3, 0),
  ('merch', 'entertainment', '周邊', 'sticker', '#7a5ea8', 1, 0),
  ('discs', 'entertainment', 'CD/碟片', 'disc-3', '#7a5ea8', 2, 0),
  ('game-top-up', 'entertainment', '遊戲儲值', 'gamepad-2', '#7a5ea8', 3, 0),
  ('subscriptions', 'entertainment', '訂閱', 'repeat', '#7a5ea8', 4, 0),
  ('tickets', 'entertainment', '門票', 'ticket', '#7a5ea8', 5, 0),
  ('public-transit', 'transport', '大眾運輸', 'bus', '#3f6fa3', 1, 0),
  ('train', 'transport', '火車', 'train-front', '#3f6fa3', 2, 0),
  ('taxi', 'transport', '計程車', 'car-taxi-front', '#3f6fa3', 3, 0),
  ('rent', 'living', '房租', 'house', '#3e8c84', 1, 0),
  ('utilities', 'living', '水電瓦斯', 'zap', '#3e8c84', 2, 0),
  ('phone-bill', 'living', '電話費', 'phone', '#3e8c84', 3, 0),
  ('books', 'learning', '書籍', 'book-open', '#5f8a3a', 1, 0),
  ('courses', 'learning', '課程', 'graduation-cap', '#5f8a3a', 2, 0),
  ('medical', 'health', '醫療', 'stethoscope', '#b3412e', 1, 0),
  ('medicine', 'health', '藥品', 'pill', '#b3412e', 2, 0),
  ('software', 'digital', '軟體', 'app-window', '#2f8aa3', 1, 0),
  ('cloud-services', 'digital', '雲端服務', 'cloud', '#2f8aa3', 2, 0),
  ('misc', 'other', '雜項', 'ellipsis', '#8a8174', 1, 0),
  ('fx-gain-loss', 'other', '匯兌損益', 'repeat', '#8a8174', 98, 1),
  ('unrecorded-cash', 'other', '未記錄的現金支出', 'wallet', '#8a8174', 99, 1),
  ('salary', 'pay', '薪資', 'briefcase', '#5f8a3a', 1, 0),
  ('dividend', 'investment', '股利', 'trending-up', '#2f8aa3', 1, 0),
  ('scholarship', 'other-income', '獎學金', 'award', '#3e8c84', 1, 0),
  ('family', 'other-income', '家人給', 'users', '#2f6f4e', 2, 0),
  ('other-income-misc', 'other-income', '其他', 'ellipsis', '#8a8174', 3, 0);

-- 預設標籤「非必要」排在記帳頁標籤面板的第一個。
INSERT INTO tags (id, name, sort_order) VALUES ('non-essential', '非必要', 0);
