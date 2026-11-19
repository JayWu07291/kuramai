package rules

import "encoding/json"

// InputOf 是內容 e 存進交易列的輸入 JSON，給測試寫讀到的交易用。e 要是補過預設值的內容。
func InputOf(e Entry) json.RawMessage {
	switch e := e.(type) {
	case Expense:
		return encodeInput(KindExpense, e)
	case Income:
		return encodeInput(KindIncome, e)
	case Transfer:
		return encodeInput(KindTransfer, e)
	case CashCount:
		return encodeInput(KindCashCount, e)
	case OpeningBalance:
		return encodeInput(KindOpeningBalance, e)
	}
	panic("不支援的交易內容")
}
