-- 讀取交易和彙總前都會找還沒補算的估算（fillPendingEstimates）。沒有這個索引時每次都掃整張 postings，
-- D1 的讀取量隨交易筆數成長；partial index 只收待補算的分錄，平常幾乎是空的（#64）。
CREATE INDEX postings_pending_estimate ON postings(tx_id) WHERE is_estimate = 1 AND fx_rate IS NULL;
