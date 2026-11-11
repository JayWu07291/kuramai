package rules

import "fmt"

// StoredTransaction 是從 Worker 讀到的一筆交易：交易列表的一筆（api-examples/transactions-200.json），
// 或 409 中目標交易現在的內容（api-examples/commit-409.json，多了 deleted_at）。
type StoredTransaction struct {
	ID            string          `json:"id"`
	Kind          string          `json:"kind"`
	Date          string          `json:"date"`
	Item          string          `json:"item"`
	Note          *string         `json:"note"`
	PaymentMethod *PaymentMethod  `json:"payment_method"`
	Version       int             `json:"version"`
	CreatedAt     string          `json:"created_at"`
	UpdatedAt     string          `json:"updated_at"`
	DeletedAt     *string         `json:"deleted_at"`
	Postings      []StoredPosting `json:"postings"`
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

// snapshot 從讀到的交易還原稽核紀錄的快照。目前只認得支出；其他交易種類由 #159 加入。
func (t StoredTransaction) snapshot() (snapshot, error) {
	if t.Kind != "expense" {
		return nil, fmt.Errorf("目前只支援修改支出，交易 %s 是 %s", t.ID, t.Kind)
	}
	var category, account *StoredPosting
	for i := range t.Postings {
		p := &t.Postings[i]
		switch {
		case p.SubcategoryID != nil && category == nil:
			category = p
		case p.PaymentAccountID != nil && account == nil:
			account = p
		default:
			return nil, fmt.Errorf("支出 %s 的分錄要是子類別和付款帳戶各一筆", t.ID)
		}
	}
	if category == nil || account == nil {
		return nil, fmt.Errorf("支出 %s 的分錄要是子類別和付款帳戶各一筆", t.ID)
	}
	s := snapshot{
		"kind":             t.Kind,
		"date":             t.Date,
		"item":             t.Item,
		"note":             t.Note,
		"subcategoryId":    *category.SubcategoryID,
		"paymentAccountId": *account.PaymentAccountID,
		"paymentMethod":    t.PaymentMethod,
		"amount":           category.Amount,
		"currency":         HomeCurrency,
	}
	// 外幣支出：金額和幣別是原幣，台幣金額只有外幣支出有，放在 homeAmount。
	if category.OrigCurrency != nil && category.OrigAmount != nil {
		s["amount"] = *category.OrigAmount
		s["currency"] = *category.OrigCurrency
		s["homeAmount"] = category.Amount
	}
	return s, nil
}
