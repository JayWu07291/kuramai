CREATE INDEX postings_pending_estimate ON postings(tx_id) WHERE is_estimate = 1 AND fx_rate IS NULL;
