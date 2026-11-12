package rules

import "fmt"

// Kind 是交易種類（GLOSSARY「交易」）。
type Kind string

const (
	KindExpense  Kind = "expense"
	KindIncome   Kind = "income"
	KindTransfer Kind = "transfer"
)

// PaymentAccount 是呼叫方讀到的一個付款帳戶。IsCash 表示現金帳戶，否則是銀行帳戶。
type PaymentAccount struct {
	ID       string
	Name     string
	Currency string
	IsCash   bool
}

// Subcategory 是呼叫方讀到的一個子類別。Kind 是它所屬主類別的種類：支出或收入。
type Subcategory struct {
	ID   string
	Kind Kind
}

// Entry 是一筆交易的內容：Expense、Income 或 Transfer。
type Entry interface {
	entry()
}

// Expense 是一筆支出的內容。
type Expense struct {
	Date             string // 交易日，YYYY-MM-DD
	Item             string
	Note             string // 選填，空字串表示沒填
	SubcategoryID    string
	PaymentAccountID string
	// PaymentMethod 是空字串時，用付款帳戶允許的第一個付款方式（FitMethod）。
	PaymentMethod PaymentMethod
	Amount        int64 // 原幣金額，正數
	Currency      string
}

// Income 是一筆收入的內容。收入沒有付款方式。PaymentAccountID 是存入帳戶。
type Income struct {
	Date             string
	Item             string
	Note             string
	SubcategoryID    string
	PaymentAccountID string
	Amount           int64
	Currency         string
}

// Transfer 是一筆轉帳的內容：錢在使用者自己的兩個付款帳戶之間移動。沒有子類別、付款方式和幣別：
// 金額的幣別是轉出和轉入帳戶的幣別。
type Transfer struct {
	Date          string
	Item          string
	Note          string
	FromAccountID string
	ToAccountID   string
	Amount        int64
}

func (Expense) entry()  {}
func (Income) entry()   {}
func (Transfer) entry() {}

// built 是一筆交易內容算出的結果：交易列的欄位、分錄（tx_id 由呼叫的一方填）和稽核紀錄的快照。
type built struct {
	kind     Kind
	date     string
	item     string
	note     *string
	method   *PaymentMethod
	postings []PostingRow
	snapshot snapshot
}

func (b built) row(txID, createdAt, updatedAt string) TransactionRow {
	return TransactionRow{
		ID:            txID,
		Kind:          string(b.kind),
		Date:          b.date,
		Item:          b.item,
		Note:          b.note,
		PaymentMethod: b.method,
		CreatedAt:     createdAt,
		UpdatedAt:     updatedAt,
	}
}

func (b built) postingsOf(txID string) []PostingRow {
	out := make([]PostingRow, len(b.postings))
	for i, p := range b.postings {
		p.TxID = txID
		out[i] = p
	}
	return out
}

// build 檢查交易內容合不合規則，並算出結果。
func build(e Entry, h History) (built, error) {
	switch e := e.(type) {
	case Expense:
		return buildExpense(e)
	case Income:
		return buildIncome(e)
	case Transfer:
		return buildTransfer(e)
	default:
		return built{}, fmt.Errorf("不支援的交易內容：%T", e)
	}
}

func buildExpense(e Expense) (built, error) {
	// 外幣支出要換匯成本或估算金額才算得出台幣，那些規則還沒移植。
	if e.Currency != HomeCurrency {
		return built{}, fmt.Errorf("目前只支援台幣支出，收到 %s", e.Currency)
	}
	method := e.PaymentMethod
	return built{
		kind:   KindExpense,
		date:   e.Date,
		item:   e.Item,
		note:   optional(e.Note),
		method: &method,
		// 子類別 +金額、付款帳戶 −金額，加總為 0。
		postings: []PostingRow{
			{SubcategoryID: &e.SubcategoryID, Amount: e.Amount},
			{PaymentAccountID: &e.PaymentAccountID, Amount: -e.Amount},
		},
		snapshot: expenseSnapshot(e),
	}, nil
}

func buildIncome(e Income) (built, error) {
	if e.Currency != HomeCurrency {
		return built{}, fmt.Errorf("目前只支援台幣收入，收到 %s", e.Currency)
	}
	return built{
		kind: KindIncome,
		date: e.Date,
		item: e.Item,
		note: optional(e.Note),
		// 存入帳戶 +金額、收入子類別 −金額，加總為 0。
		postings: []PostingRow{
			{PaymentAccountID: &e.PaymentAccountID, Amount: e.Amount},
			{SubcategoryID: &e.SubcategoryID, Amount: -e.Amount},
		},
		snapshot: incomeSnapshot(e),
	}, nil
}

func buildTransfer(e Transfer) (built, error) {
	return built{
		kind: KindTransfer,
		date: e.Date,
		item: e.Item,
		note: optional(e.Note),
		// 轉入帳戶 +金額、轉出帳戶 −金額，加總為 0。兩邊都是付款帳戶，不碰子類別。
		postings: []PostingRow{
			{PaymentAccountID: &e.ToAccountID, Amount: e.Amount},
			{PaymentAccountID: &e.FromAccountID, Amount: -e.Amount},
		},
		snapshot: transferSnapshot(e),
	}, nil
}

func transferSnapshot(e Transfer) snapshot {
	return snapshot{
		"kind":          KindTransfer,
		"date":          e.Date,
		"item":          e.Item,
		"note":          optional(e.Note),
		"fromAccountId": e.FromAccountID,
		"toAccountId":   e.ToAccountID,
		"amount":        e.Amount,
	}
}

func expenseSnapshot(e Expense) snapshot {
	return snapshot{
		"kind":             KindExpense,
		"date":             e.Date,
		"item":             e.Item,
		"note":             optional(e.Note),
		"subcategoryId":    e.SubcategoryID,
		"paymentAccountId": e.PaymentAccountID,
		"paymentMethod":    e.PaymentMethod,
		"amount":           e.Amount,
		"currency":         e.Currency,
	}
}

// incomeSnapshot 和支出的欄位相同，付款方式是 null：支出改成收入時，付款方式記成改為 null。
func incomeSnapshot(e Income) snapshot {
	return snapshot{
		"kind":             KindIncome,
		"date":             e.Date,
		"item":             e.Item,
		"note":             optional(e.Note),
		"subcategoryId":    e.SubcategoryID,
		"paymentAccountId": e.PaymentAccountID,
		"paymentMethod":    nil,
		"amount":           e.Amount,
		"currency":         e.Currency,
	}
}
