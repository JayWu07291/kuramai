package rules

import "encoding/json"

// InputOf 是內容 e 存進交易列的輸入 JSON，給測試寫讀到的交易用。e 要是補過預設值的內容。
func InputOf(e Entry) json.RawMessage {
	return encodeInput(e)
}
