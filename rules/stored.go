package rules

import "fmt"

// StoredTransaction 是從 Worker 讀到的一筆交易：交易列表的一筆（api-examples/transactions-200.json），
// 或 409 中目標交易現在的內容（api-examples/commit-409.json，多了 deleted_at）。
type StoredTransaction struct {
	ID            string         `json:"id"`
	Kind          string         `json:"kind"`
	Date          string         `json:"date"`
	Item          string         `json:"item"`
	MerchantID    *string        `json:"merchant_id"`
	Note          *string        `json:"note"`
	PaymentMethod *PaymentMethod `json:"payment_method"`
	Version       int            `json:"version"`
	CreatedAt     string         `json:"created_at"`
	UpdatedAt     string         `json:"updated_at"`
	DeletedAt     *string        `json:"deleted_at"`
	// ActualAmount 是現金盤點的實際金額，其他交易是 null。
	ActualAmount *int64          `json:"actual_amount"`
	Postings     []StoredPosting `json:"postings"`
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

// row 是讀到的內容原樣的交易列（沒有刪除）。
func (t StoredTransaction) row() TransactionRow {
	return TransactionRow{
		ID: t.ID, Kind: t.Kind, Date: t.Date, Item: t.Item, MerchantID: t.MerchantID, Note: t.Note,
		PaymentMethod: t.PaymentMethod, ActualAmount: t.ActualAmount, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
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

// snapshot 從讀到的交易還原稽核紀錄的快照。認得支出、收入、轉帳、現金盤點和期初餘額。
// 先還原成交易內容（Expense、Income、Transfer、CashCount 或 OpeningBalance），和新的內容用同一個快照函式，兩邊的欄位才不會對不上。
func (t StoredTransaction) snapshot() (snapshot, error) {
	switch Kind(t.Kind) {
	case KindExpense, KindIncome:
		return t.categorizedSnapshot()
	case KindTransfer:
		return t.transferSnapshot()
	case KindCashCount:
		return t.cashCountSnapshot()
	case KindOpeningBalance:
		return t.openingSnapshot()
	default:
		return nil, fmt.Errorf("目前不能修改 %s 交易（%s）", t.Kind, t.ID)
	}
}

func (t StoredTransaction) note() string {
	if t.Note == nil {
		return ""
	}
	return *t.Note
}

func (t StoredTransaction) merchant() string {
	if t.MerchantID == nil {
		return ""
	}
	return *t.MerchantID
}

// categorizedSnapshot 還原支出或收入：一筆分錄記在子類別、一筆記在付款帳戶。
// 支出的子類別是 +金額，收入的子類別是 −金額，金額一律取正數。
func (t StoredTransaction) categorizedSnapshot() (snapshot, error) {
	var subcategory, account *StoredPosting
	for i := range t.Postings {
		p := &t.Postings[i]
		switch {
		case p.SubcategoryID != nil && subcategory == nil:
			subcategory = p
		case p.PaymentAccountID != nil && account == nil:
			account = p
		default:
			return nil, fmt.Errorf("%s %s 的分錄要是子類別和付款帳戶各一筆", t.Kind, t.ID)
		}
	}
	if subcategory == nil || account == nil {
		return nil, fmt.Errorf("%s %s 的分錄要是子類別和付款帳戶各一筆", t.Kind, t.ID)
	}
	amount, currency := abs(subcategory.Amount), HomeCurrency
	foreign := subcategory.OrigCurrency != nil && subcategory.OrigAmount != nil
	if foreign {
		amount, currency = abs(*subcategory.OrigAmount), *subcategory.OrigCurrency
	}
	var s snapshot
	if Kind(t.Kind) == KindIncome {
		s = incomeSnapshot(Income{
			Date: t.Date, Item: t.Item, MerchantID: t.merchant(), Note: t.note(), SubcategoryID: *subcategory.SubcategoryID,
			PaymentAccountID: *account.PaymentAccountID, Amount: amount, Currency: currency,
		})
	} else {
		e := Expense{
			Date: t.Date, Item: t.Item, MerchantID: t.merchant(), Note: t.note(), SubcategoryID: *subcategory.SubcategoryID,
			PaymentAccountID: *account.PaymentAccountID, Amount: amount, Currency: currency,
		}
		if t.PaymentMethod != nil {
			e.PaymentMethod = *t.PaymentMethod
		}
		s = expenseSnapshot(e)
	}
	// 外幣交易：金額和幣別是原幣，台幣金額只有外幣交易有，放在 homeAmount。
	if foreign {
		s["homeAmount"] = abs(subcategory.Amount)
	}
	return s, nil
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

// transferSnapshot 還原轉帳：轉入帳戶 +金額、轉出帳戶 −金額，金額是各自帳戶的幣別。
// 兌換的兩邊幣別不同（只有一邊有原幣金額），換到的金額是轉入那邊的金額；外幣換回台幣還多一筆匯兌損益，不放進快照。
func (t StoredTransaction) transferSnapshot() (snapshot, error) {
	var from, to, gainLoss *StoredPosting
	for i := range t.Postings {
		p := &t.Postings[i]
		switch {
		case p.PaymentAccountID == nil && p.SubcategoryID != nil && *p.SubcategoryID == FxGainLossID && gainLoss == nil:
			gainLoss = p
		case p.PaymentAccountID == nil:
			return nil, fmt.Errorf("轉帳 %s 的分錄只能記在付款帳戶上", t.ID)
		case p.side() > 0 && to == nil:
			to = p
		case p.side() < 0 && from == nil:
			from = p
		default:
			return nil, fmt.Errorf("轉帳 %s 的分錄要是轉出和轉入各一筆", t.ID)
		}
	}
	if from == nil || to == nil {
		return nil, fmt.Errorf("轉帳 %s 的分錄要是轉出和轉入各一筆", t.ID)
	}
	e := Transfer{
		Date: t.Date, Item: t.Item, Note: t.note(),
		FromAccountID: *from.PaymentAccountID, ToAccountID: *to.PaymentAccountID, Amount: abs(from.side()),
	}
	if (from.OrigAmount == nil) != (to.OrigAmount == nil) {
		e.ToAmount = to.side()
	}
	return transferSnapshot(e), nil
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
