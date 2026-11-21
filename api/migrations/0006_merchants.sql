CREATE TABLE merchants (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  last_subcategory_id TEXT REFERENCES subcategories(id),
  last_payment_account_id TEXT REFERENCES payment_accounts(id),
  last_item TEXT
);

ALTER TABLE transactions ADD COLUMN merchant_id TEXT REFERENCES merchants(id);
