-- 外幣對台幣的匯率（rate：1 單位外幣等於多少台幣），每天每個幣別只向外部抓一次。
-- date 是交易日；記帳頁即時顯示和寫入交易都先查這張表。
CREATE TABLE fx_rates (
  currency TEXT NOT NULL,
  date TEXT NOT NULL,
  rate REAL NOT NULL,
  fetched_at TEXT NOT NULL,
  PRIMARY KEY (currency, date)
);
