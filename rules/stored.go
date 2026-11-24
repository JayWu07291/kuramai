package rules

import (
	"fmt"
	"maps"
)

type StoredTransaction struct {
	TransactionRow
	Version  int             `json:"version"`
	Postings []StoredPosting `json:"postings"`
}

type StoredPosting struct {
	PaymentAccountID *string  `json:"payment_account_id"`
	SubcategoryID    *string  `json:"subcategory_id"`
	Amount           int64    `json:"amount"`
	OrigCurrency     *string  `json:"orig_currency"`
	OrigAmount       *int64   `json:"orig_amount"`
	FxRate           *float64 `json:"fx_rate"`
	IsEstimate       bool     `json:"is_estimate"`
}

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
		s = cashCountSnapshot(e, countDifference(t))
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

func (p StoredPosting) side() int64 {
	return sideOf(p.OrigAmount, p.Amount)
}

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
