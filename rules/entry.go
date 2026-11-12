package rules

import (
	"fmt"
	"strings"
	"time"
)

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
	// Icon 是圖示代號，空字串表示沒有。SortOrder 是帳戶頁和記帳頁的順序。
	Icon      string
	SortOrder int
	// Archived 的付款帳戶不出現在記帳頁，舊交易照常顯示。
	Archived bool
}

// Subcategory 是呼叫方讀到的一個子類別。Kind 是它所屬主類別的種類：支出或收入。
// IsSystem 表示系統子類別（例如「匯兌損益」）：由系統使用，不能封存，也不在記帳頁的可選清單中。
type Subcategory struct {
	ID         string
	CategoryID string
	Kind       Kind
	Name       string
	Icon       string // 空字串表示沒有
	Color      string // #rrggbb，空字串表示沒有
	SortOrder  int
	IsSystem   bool
	Archived   bool
}

// Entry 是一筆交易的內容：Expense、Income 或 Transfer。
type Entry interface {
	entry()
}

// Expense 是一筆支出的內容。
type Expense struct {
	Date string // 交易日，YYYY-MM-DD
	// Item 是空字串時，用子類別名。
	Item string
	// MerchantID 是店家，空字串表示沒有店家。
	MerchantID       string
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
	MerchantID       string
	Note             string
	SubcategoryID    string
	PaymentAccountID string
	Amount           int64
	Currency         string
}

// Transfer 是一筆轉帳的內容：錢在使用者自己的兩個付款帳戶之間移動。沒有子類別、付款方式和幣別：
// 金額的幣別是轉出和轉入帳戶的幣別。
type Transfer struct {
	Date string
	Item string
	// MerchantID 一定要是空字串：轉帳和兌換沒有店家。欄位留著，是為了擋下從支出切到轉帳時沒清掉的店家。
	MerchantID    string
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
	merchant *string
	// last 是支出或收入記在店家上的偏好（子類別、付款帳戶、品項），見 settings.useMerchant。
	last     Prefill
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
		MerchantID:    b.merchant,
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

// build 檢查交易內容合不合規則，並算出結果。不合規則時回傳 *InputError。
// kept 是修改時交易原本記在上面的付款帳戶和子類別：它們封存了也可以留著，封存的帳戶和子類別上的舊交易才改得了。新增時是 nil。
func build(e Entry, h History, kept map[string]bool) (built, error) {
	u := usable{h, kept}
	switch e := e.(type) {
	case Expense:
		return buildExpense(e, u)
	case Income:
		return buildIncome(e, u)
	case Transfer:
		return buildTransfer(e, u)
	default:
		return built{}, fmt.Errorf("不支援的交易內容：%T", e)
	}
}

// checkCommon 檢查每種交易都有的交易日和金額。
func checkCommon(date string, amount int64) error {
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return inputError(CodeInvalidDate, "交易日必須是 YYYY-MM-DD 格式的日期")
	}
	if amount <= 0 {
		return inputError(CodeInvalidAmount, "金額必須大於 0")
	}
	return nil
}

// usable 是交易可以記的付款帳戶和子類別：沒有封存的，加上 kept（修改時交易原本記在上面的）。
// 封存的主類別底下的子類別也算封存（GLOSSARY「封存」）。
type usable struct {
	History
	kept map[string]bool
}

func (u usable) paymentAccount(id string) (PaymentAccount, bool) {
	for _, a := range u.PaymentAccounts {
		if a.ID == id {
			return a, !a.Archived || u.kept[id]
		}
	}
	return PaymentAccount{}, false
}

func (u usable) subcategoryArchived(s Subcategory) bool {
	if s.Archived {
		return true
	}
	c, _ := find(u.Categories, func(c Category) bool { return c.ID == s.CategoryID })
	return c.Archived
}

// checkSubcategory：支出記在支出子類別上，收入記在收入子類別上。
func (u usable) checkSubcategory(kind Kind, id string) (Subcategory, error) {
	for _, s := range u.Subcategories {
		if s.ID == id && s.Kind == kind && (!u.subcategoryArchived(s) || u.kept[id]) {
			return s, nil
		}
	}
	if kind == KindIncome {
		return Subcategory{}, inputError(CodeInvalidSubcategory, "收入必須記在一個收入子類別上")
	}
	return Subcategory{}, inputError(CodeInvalidSubcategory, "支出必須記在一個支出子類別上")
}

// categorized 是支出或收入檢查過的付款帳戶和子類別。
type categorized struct {
	account     PaymentAccount
	subcategory Subcategory
}

// itemOf 是存進交易的品項：去掉前後空白，沒填時用子類別名（GLOSSARY「品項」）。
func (c categorized) itemOf(item string) string {
	if item = strings.TrimSpace(item); item != "" {
		return item
	}
	return c.subcategory.Name
}

// checkCategorized 檢查支出或收入，回傳付款帳戶和子類別。
func checkCategorized(kind Kind, date string, amount int64, subcategoryID, accountID, merchantID string, method PaymentMethod, currency string, h usable) (categorized, error) {
	if err := checkCommon(date, amount); err != nil {
		return categorized{}, err
	}
	subcategory, err := h.checkSubcategory(kind, subcategoryID)
	if err != nil {
		return categorized{}, err
	}
	if _, ok := find(h.Merchants, func(m Merchant) bool { return m.ID == merchantID }); merchantID != "" && !ok {
		return categorized{}, inputError(CodeInvalidMerchant, "找不到這個店家")
	}
	account, ok := h.paymentAccount(accountID)
	if !ok {
		return categorized{}, inputError(CodeInvalidPaymentAccount, "必須選擇一個付款帳戶")
	}
	rule, err := CategorizedRule(kind, account, method, currency)
	if err != nil {
		return categorized{}, err
	}
	// 外幣支出和收入要換匯成本或估算金額才算得出台幣，那些計算由 #162、#163 移植。
	if rule.Mode != ModeHome {
		return categorized{}, inputError(CodeNotSupportedYet, fmt.Sprintf("目前只支援台幣交易，這筆是 %s", rule.Mode))
	}
	return categorized{account, subcategory}, nil
}

func buildExpense(e Expense, h usable) (built, error) {
	c, err := checkCategorized(KindExpense, e.Date, e.Amount, e.SubcategoryID, e.PaymentAccountID, e.MerchantID, e.PaymentMethod, e.Currency, h)
	if err != nil {
		return built{}, err
	}
	e.Item, e.Note = c.itemOf(e.Item), strings.TrimSpace(e.Note)
	e.PaymentMethod = FitMethod(c.account.IsCash, e.PaymentMethod)
	method := e.PaymentMethod
	return built{
		kind:     KindExpense,
		date:     e.Date,
		item:     e.Item,
		merchant: optional(e.MerchantID),
		last:     Prefill{SubcategoryID: e.SubcategoryID, PaymentAccountID: e.PaymentAccountID, Item: e.Item},
		note:     optional(e.Note),
		method:   &method,
		// 子類別 +金額、付款帳戶 −金額，加總為 0。
		postings: []PostingRow{
			{SubcategoryID: &e.SubcategoryID, Amount: e.Amount},
			{PaymentAccountID: &e.PaymentAccountID, Amount: -e.Amount},
		},
		snapshot: expenseSnapshot(e),
	}, nil
}

func buildIncome(e Income, h usable) (built, error) {
	c, err := checkCategorized(KindIncome, e.Date, e.Amount, e.SubcategoryID, e.PaymentAccountID, e.MerchantID, "", e.Currency, h)
	if err != nil {
		return built{}, err
	}
	e.Item, e.Note = c.itemOf(e.Item), strings.TrimSpace(e.Note)
	return built{
		kind:     KindIncome,
		date:     e.Date,
		item:     e.Item,
		merchant: optional(e.MerchantID),
		last:     Prefill{SubcategoryID: e.SubcategoryID, PaymentAccountID: e.PaymentAccountID, Item: e.Item},
		note:     optional(e.Note),
		// 存入帳戶 +金額、收入子類別 −金額，加總為 0。
		postings: []PostingRow{
			{PaymentAccountID: &e.PaymentAccountID, Amount: e.Amount},
			{SubcategoryID: &e.SubcategoryID, Amount: -e.Amount},
		},
		snapshot: incomeSnapshot(e),
	}, nil
}

func buildTransfer(e Transfer, h usable) (built, error) {
	if err := checkCommon(e.Date, e.Amount); err != nil {
		return built{}, err
	}
	// 在帳戶和幣別之前檢查：兌換（還不支援）有店家時也回這個原因。
	if e.MerchantID != "" {
		return built{}, inputError(CodeInvalidMerchant, "轉帳和兌換沒有店家")
	}
	// 同一個帳戶不用查帳戶就知道，先擋下：帳戶不存在時也回 SAME_ACCOUNT。
	if e.FromAccountID == e.ToAccountID {
		return built{}, sameAccount()
	}
	from, okFrom := h.paymentAccount(e.FromAccountID)
	to, okTo := h.paymentAccount(e.ToAccountID)
	if !okFrom || !okTo {
		return built{}, inputError(CodeInvalidPaymentAccount, "轉出和轉入都必須是付款帳戶")
	}
	rule, err := TransferRule(from, to)
	if err != nil {
		return built{}, err
	}
	// 同幣別外幣帳戶之間的轉帳和兌換由 #162 移植。
	if rule.Mode != ModeTransfer {
		return built{}, inputError(CodeNotSupportedYet, fmt.Sprintf("目前只支援台幣帳戶之間的轉帳，這筆是 %s", rule.Mode))
	}
	e.Item, e.Note = strings.TrimSpace(e.Item), strings.TrimSpace(e.Note)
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
		"merchantId":       optional(e.MerchantID),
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
		"merchantId":       optional(e.MerchantID),
		"note":             optional(e.Note),
		"subcategoryId":    e.SubcategoryID,
		"paymentAccountId": e.PaymentAccountID,
		"paymentMethod":    nil,
		"amount":           e.Amount,
		"currency":         e.Currency,
	}
}
