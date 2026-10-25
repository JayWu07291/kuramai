-- 向外部抓匯率失敗的時間：10 分鐘內同一個幣別和交易日不再抓，匯率服務掛掉時讀取才不會每次都卡住重試。
-- 抓到匯率時刪掉那一列。
CREATE TABLE fx_failures (
  currency TEXT NOT NULL,
  date TEXT NOT NULL,
  failed_at TEXT NOT NULL,
  PRIMARY KEY (currency, date)
);
