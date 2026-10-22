-- 預設小類顏色換成 02 帳本紙的大地色（docs/design/options/02-ledger-paper/DESIGN.md）。
-- 只改還是預設值的顏色；使用者自己改過的顏色不動。

UPDATE accounts SET color = CASE color
    WHEN '#f59e0b' THEN '#c2703d' -- 飲食
    WHEN '#ec4899' THEN '#b5577a' -- 消費
    WHEN '#8b5cf6' THEN '#7a5ea8' -- 娛樂
    WHEN '#3b82f6' THEN '#3f6fa3' -- 交通
    WHEN '#14b8a6' THEN '#3e8c84' -- 生活
    WHEN '#22c55e' THEN '#5f8a3a' -- 學習、薪資
    WHEN '#ef4444' THEN '#b3412e' -- 健康
    WHEN '#06b6d4' THEN '#2f8aa3' -- 數位、股利
    WHEN '#9ca3af' THEN '#8a8174' -- 其他
    WHEN '#eab308' THEN '#3e8c84' -- 獎學金
    WHEN '#f97316' THEN '#2f6f4e' -- 家人給
  END
WHERE type IN ('expense', 'income')
  AND color IN ('#f59e0b', '#ec4899', '#8b5cf6', '#3b82f6', '#14b8a6', '#22c55e', '#ef4444', '#06b6d4', '#9ca3af', '#eab308', '#f97316');
