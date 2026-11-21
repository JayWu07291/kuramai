CREATE TABLE fx_failures (
  currency TEXT NOT NULL,
  date TEXT NOT NULL,
  failed_at TEXT NOT NULL,
  PRIMARY KEY (currency, date)
);
