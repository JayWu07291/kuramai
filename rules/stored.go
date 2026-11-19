package rules

import (
	"fmt"
	"maps"
)

// StoredTransaction 是從 Worker 讀到的一筆交易：交易列表的一筆（api-examples/transactions-200.json），
// 或 409 中目標交易現在的內容（api-examples/commit-409.json，多了 deleted_at）。
// 交易列的欄位只寫在 TransactionRow：這裡內嵌它，再加上版本和分錄。JSON 的格式不變。
type StoredTransaction struct {
	TransactionRow
	Version  int             `json:"version"`
	Postings []StoredPosting `json:"postings"`
}

// StoredPosting 是讀到的一筆分錄，欄位和 PostingRow 相同，只是不帶 tx_id。
type StoredPosting struct {
	PaymentAccountID *string  `json:"payment_account_id"`
	SubcategoryID    *string  `json:"subcategory_id"`
	Amount           int64    `json:"amount"`
	OrigCurrency     *string  `json:"orig_currency"`
	OrigAmount       *int64   `json:"orig_amount"`
	FxRate           *float64 `json:"fx_rate"`
	IsEstimate       bool     `json:"is_estimate"`
}

// postingRows 是讀到的分錄，依讀到的順序，帶上 tx_id。
func (t StoredTransaction) postingRows() []*PostingRow {
	ps := make([]*PostingRow, len(t.Postings))
	for i, p := range t.Postings {
		ps[i] = &PostingRow{
			TxID: t.ID, PaymentAccountID: p.PaymentAccountID, SubcategoryID: p.SubcategoryID, Amount: p.Amount,
			OrigCurrency: p.OrigCurrency, OrigAmount: p.OrigAmount, FxRate: p.FxRate, IsEstimate: p.IsEstimate,
		}
	}
	return ps
}

// snapshot 是讀到的交易的稽核快照，old 是它解碼出的內容（Decode）。和新的內容用同一個快照函式，兩邊的欄位才不會對不上。
// 輸入的欄位來自 old；結果的欄位來自分錄：外幣交易的台幣金額（homeAmount），和現金盤點的差額。
// accounts 是全部的付款帳戶：期初餘額的快照依帳戶的幣別決定有沒有原幣金額。
func (t StoredTransaction) snapshot(old Entry, accounts []PaymentAccount) (snapshot, error) {
	var s snapshot
	switch e := old.(type) {
	case Expense:
		s = expenseSnapshot(e)
	case Income:
		s = incomeSnapshot(e)
	case Transfer:
		return transferSnapshot(e), nil
	case CashCount:
		// 差額是「未記錄的現金支出」那邊的金額（外幣是原幣）。
		var difference int64
		for _, p := range t.Postings {
			if p.SubcategoryID != nil {
				difference = p.side()
			}
		}
		s = cashCountSnapshot(e, difference)
	case OpeningBalance:
		account, ok := find(accounts, func(a PaymentAccount) bool { return a.ID == e.PaymentAccountID })
		if !ok {
			return nil, fmt.Errorf("找不到期初餘額 %s 的付款帳戶 %s", t.ID, e.PaymentAccountID)
		}
		return openingSnapshot(e, account.Currency != HomeCurrency), nil
	default:
		return nil, fmt.Errorf("不支援的交易內容：%T", old)
	}
	postings := make([]PostingRow, len(t.Postings))
	for i, p := range t.postingRows() {
		postings[i] = *p
	}
	return withHomeAmount(s, postings), nil
}

// withHomeAmount 在支出、收入或現金盤點的快照加上外幣交易的台幣金額（homeAmount）：
// 取自記在子類別、有原幣金額的分錄。台幣交易沒有這個欄位。postings 是這筆交易的分錄。
func withHomeAmount(s snapshot, postings []PostingRow) snapshot {
	for _, p := range postings {
		if p.SubcategoryID != nil && p.OrigCurrency != nil {
			s = maps.Clone(s)
			s["homeAmount"] = abs(p.Amount)
			return s
		}
	}
	return s
}

// side 是分錄在它的帳戶的幣別中的金額：外幣分錄是原幣金額，台幣分錄是台幣金額。
// 依換匯成本計算的分錄在補算前台幣金額是 0，所以轉出和轉入要看這個金額的正負號。
func (p StoredPosting) side() int64 {
	return sideOf(p.OrigAmount, p.Amount)
}

// sideOf 是 side 的規則，給還沒存進 D1 的 PostingRow 用。
func sideOf(orig *int64, amount int64) int64 {
	if orig != nil {
		return *orig
	}
	return amount
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
