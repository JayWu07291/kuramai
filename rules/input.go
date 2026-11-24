package rules

import (
	"encoding/json"
	"fmt"
)

func encodeInput(e Entry) json.RawMessage {
	body, err := json.Marshal(e)
	if err != nil {
		panic(err)
	}
	k, _ := json.Marshal(e.kind())
	out := append([]byte(`{"kind":`), k...)
	out = append(out, ',')
	return append(out, body[1:]...)
}

func withMarketRate(input json.RawMessage, rate *float64) json.RawMessage {
	r, _ := json.Marshal(rate)
	out := append([]byte{}, input[:len(input)-1]...)
	out = append(out, `,"marketRate":`...)
	out = append(out, r...)
	return append(out, '}')
}

func marketRateOf(t StoredTransaction) *float64 {
	var v struct {
		MarketRate *float64 `json:"marketRate"`
	}
	if json.Unmarshal(t.Input, &v) != nil {
		return nil
	}
	return v.MarketRate
}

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
