package rules

import (
	"encoding/json"
	"fmt"
)

// 輸入（ADR-0013）：使用者記的內容存成交易列的 1 個 JSON 物件（TransactionRow.Input），
// 放交易種類和完整的 Entry。品項和付款方式存補過預設值的值，子類別改名後舊交易的品項不變。
// 分錄和交易列的其他欄位是從輸入算出的結果。
//
// 格式是 1 層的物件：kind，加上 Entry 的欄位（見各 Entry 型別的 json 標籤）。例：
//
//	{"kind":"expense","date":"2026-11-11","item":"午餐","merchantId":"","note":"","subcategoryId":"lunch",
//	 "paymentAccountId":"cash","paymentMethod":"cash","amount":180,"currency":"TWD","homeAmount":0}

// encodeInput 是交易種類 kind 和內容 e 的輸入 JSON。e 要是補過預設值的內容。
func encodeInput(kind Kind, e Entry) json.RawMessage {
	body, err := json.Marshal(e)
	if err != nil {
		// Entry 只有字串和整數欄位，不會編碼失敗。
		panic(err)
	}
	k, _ := json.Marshal(kind)
	out := append([]byte(`{"kind":`), k...)
	out = append(out, ',')
	return append(out, body[1:]...)
}

// Decode 把讀到的交易解回它的內容（Expense、Income、Transfer、CashCount 或 OpeningBalance）：
// 修改表單和稽核紀錄的舊值用它。只讀輸入的 JSON，不看分錄。
// 沒有輸入（這個欄位加入前存的交易）、JSON 解不出來，或輸入的種類和交易列不同時回傳錯誤，不回傳猜的內容。
func Decode(t StoredTransaction) (Entry, error) {
	if len(t.Input) == 0 || string(t.Input) == "null" {
		return nil, fmt.Errorf("交易 %s 沒有輸入，解不出內容", t.ID)
	}
	var head struct {
		Kind Kind `json:"kind"`
	}
	if err := json.Unmarshal(t.Input, &head); err != nil {
		return nil, fmt.Errorf("交易 %s 的輸入不是 JSON 物件：%w", t.ID, err)
	}
	if head.Kind != Kind(t.Kind) {
		return nil, fmt.Errorf("交易 %s 的輸入種類是 %q，交易列是 %q", t.ID, head.Kind, t.Kind)
	}
	var e Entry
	var err error
	switch head.Kind {
	case KindExpense:
		e, err = decodeAs[Expense](t.Input)
	case KindIncome:
		e, err = decodeAs[Income](t.Input)
	case KindTransfer:
		e, err = decodeAs[Transfer](t.Input)
	case KindCashCount:
		e, err = decodeAs[CashCount](t.Input)
	case KindOpeningBalance:
		e, err = decodeAs[OpeningBalance](t.Input)
	default:
		return nil, fmt.Errorf("交易 %s 的輸入種類 %q 不認得", t.ID, head.Kind)
	}
	if err != nil {
		return nil, fmt.Errorf("交易 %s 的輸入解不出來：%w", t.ID, err)
	}
	return e, nil
}

func decodeAs[E Entry](data json.RawMessage) (E, error) {
	var e E
	err := json.Unmarshal(data, &e)
	return e, err
}
