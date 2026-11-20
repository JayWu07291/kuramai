package rules

import (
	"encoding/json"
	"maps"
	"slices"
)

// InputOf 是內容 e 存進交易列的輸入 JSON（市場匯率是 null），給測試寫讀到的交易用。e 要是補過預設值的內容。
func InputOf(e Entry) json.RawMessage {
	return withMarketRate(encodeInput(e), nil)
}

// Transaction 是記憶體帳本中 id 是 id 的交易，給測試檢查套用後的帳本用：對外的查詢只有帳上餘額和換匯成本。
func (l Ledger) Transaction(id string) (StoredTransaction, bool) {
	t, ok := l.txs[id]
	return t, ok
}

// Transactions 是記憶體帳本中的全部交易（包含已刪除的），依 id 排序：給性質測試挑選修改的目標和重放用。
func (l Ledger) Transactions() []StoredTransaction {
	out := make([]StoredTransaction, 0, len(l.txs))
	for _, id := range slices.Sorted(maps.Keys(l.txs)) {
		out = append(out, l.txs[id])
	}
	return out
}

// Settings 是記憶體帳本的設定，給測試檢查套用後的設定用。
func (l Ledger) Settings() Settings {
	return l.settings
}
