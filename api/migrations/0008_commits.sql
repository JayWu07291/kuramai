-- 送出編號：APP 每次送出帶一個 UUID（commitId）。成功寫入時記住編號和當時的回應（JSON 字串）。
-- 回應在網路上遺失後，APP 用同一個編號重送：Worker 回當時的回應，不再寫入（#165）。
-- 只記成功的送出：失敗的送出沒有寫入，用同一個編號重送就是再試一次。
-- created_at 是 Worker 寫入的時間（ISO 8601 UTC）。超過 30 天的列在之後的送出裡刪除。
CREATE TABLE commits (
  id TEXT PRIMARY KEY,
  response TEXT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE INDEX commits_created_at ON commits(created_at);
