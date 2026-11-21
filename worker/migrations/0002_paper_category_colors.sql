UPDATE accounts SET color = CASE color
    WHEN '#f59e0b' THEN '#c2703d'
    WHEN '#ec4899' THEN '#b5577a'
    WHEN '#8b5cf6' THEN '#7a5ea8'
    WHEN '#3b82f6' THEN '#3f6fa3'
    WHEN '#14b8a6' THEN '#3e8c84'
    WHEN '#22c55e' THEN '#5f8a3a'
    WHEN '#ef4444' THEN '#b3412e'
    WHEN '#06b6d4' THEN '#2f8aa3'
    WHEN '#9ca3af' THEN '#8a8174'
    WHEN '#eab308' THEN '#3e8c84'
    WHEN '#f97316' THEN '#2f6f4e'
  END
WHERE type IN ('expense', 'income')
  AND color IN ('#f59e0b', '#ec4899', '#8b5cf6', '#3b82f6', '#14b8a6', '#22c55e', '#ef4444', '#06b6d4', '#9ca3af', '#eab308', '#f97316');
