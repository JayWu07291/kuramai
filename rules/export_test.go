package rules

import "encoding/json"

// InputOf 是內容 e 存進交易列的輸入 JSON，給測試寫讀到的交易用。e 要是補過預設值的內容。
func InputOf(e Entry) json.RawMessage {
	return encodeInput(e)
}

// Transaction 是記憶體帳本中 id 是 id 的交易，給測試檢查套用後的帳本用：對外的查詢只有帳上餘額和換匯成本。
func (l Ledger) Transaction(id string) (StoredTransaction, bool) {
	t, ok := l.txs[id]
	return t, ok
}

// Settings 是記憶體帳本的設定，給測試檢查套用後的設定用。
func (l Ledger) Settings() Settings {
	return l.settings
}
