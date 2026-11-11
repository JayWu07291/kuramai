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
// 支出先還原成 Expense，和新的內容用同一個 expenseSnapshot，兩邊的欄位才不會對不上。
func (t StoredTransaction) snapshot() (snapshot, error) {
	if t.Kind != "expense" {
		return nil, fmt.Errorf("目前只支援修改支出，交易 %s 是 %s", t.ID, t.Kind)
	}
	var subcategory, account *StoredPosting
	for i := range t.Postings {
		p := &t.Postings[i]
		switch {
		case p.SubcategoryID != nil && subcategory == nil:
			subcategory = p
		case p.PaymentAccountID != nil && account == nil:
			account = p
		default:
			return nil, fmt.Errorf("支出 %s 的分錄要是子類別和付款帳戶各一筆", t.ID)
		}
	}
	if subcategory == nil || account == nil {
		return nil, fmt.Errorf("支出 %s 的分錄要是子類別和付款帳戶各一筆", t.ID)
	}
	e := Expense{
		Date:             t.Date,
		Item:             t.Item,
		SubcategoryID:    *subcategory.SubcategoryID,
		PaymentAccountID: *account.PaymentAccountID,
		Amount:           subcategory.Amount,
		Currency:         HomeCurrency,
	}
	if t.Note != nil {
		e.Note = *t.Note
	}
	if t.PaymentMethod != nil {
		e.PaymentMethod = *t.PaymentMethod
	}
	foreign := subcategory.OrigCurrency != nil && subcategory.OrigAmount != nil
	if foreign {
		e.Amount, e.Currency = *subcategory.OrigAmount, *subcategory.OrigCurrency
	}
	s := expenseSnapshot(e)
	// 外幣支出：金額和幣別是原幣，台幣金額只有外幣支出有，放在 homeAmount。
	if foreign {
		s["homeAmount"] = subcategory.Amount
	}
	return s, nil
}
