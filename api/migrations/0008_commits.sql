CREATE TABLE commits (
  id TEXT PRIMARY KEY,
  response TEXT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE INDEX commits_created_at ON commits(created_at);
