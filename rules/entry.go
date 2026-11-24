package rules

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

type Kind string

const (
	KindExpense        Kind = "expense"
	KindIncome         Kind = "income"
	KindTransfer       Kind = "transfer"
	KindCashCount      Kind = "cash_count"
	KindOpeningBalance Kind = "opening_balance"
)

var multipliers = map[Kind]int64{KindExpense: -1, KindIncome: 1, KindTransfer: 1}

func Signed(kind Kind, amount int64) int64 { return multipliers[kind] * amount }

type PaymentAccount struct {
	ID        string
	Name      string
	Currency  string
	IsCash    bool
	Icon      string
	SortOrder int
	Archived  bool
}

type Subcategory struct {
	ID         string
	CategoryID string
	Kind       Kind
	Name       string
	Icon       string
	Color      string
	SortOrder  int
	IsSystem   bool
	Archived   bool
}

type Entry interface {
	kind() Kind
}

type Expense struct {
	Date             string        `json:"date"`
	Item             string        `json:"item"`
	MerchantID       string        `json:"merchantId"`
	Note             string        `json:"note"`
	SubcategoryID    string        `json:"subcategoryId"`
	PaymentAccountID string        `json:"paymentAccountId"`
	PaymentMethod    PaymentMethod `json:"paymentMethod"`
	Amount           int64         `json:"amount"`
	Currency         string        `json:"currency"`
	HomeAmount       int64         `json:"homeAmount"`
	TagIDs           []string      `json:"tagIds,omitempty"`
}

type Income struct {
	Date             string   `json:"date"`
	Item             string   `json:"item"`
	MerchantID       string   `json:"merchantId"`
	Note             string   `json:"note"`
	SubcategoryID    string   `json:"subcategoryId"`
	PaymentAccountID string   `json:"paymentAccountId"`
	Amount           int64    `json:"amount"`
	Currency         string   `json:"currency"`
	TagIDs           []string `json:"tagIds,omitempty"`
}

type Transfer struct {
	Date          string   `json:"date"`
	Item          string   `json:"item"`
	MerchantID    string   `json:"merchantId"`
	Note          string   `json:"note"`
	FromAccountID string   `json:"fromAccountId"`
	ToAccountID   string   `json:"toAccountId"`
	Amount        int64    `json:"amount"`
	ToAmount      int64    `json:"toAmount"`
	TagIDs        []string `json:"tagIds,omitempty"`
}

func (Expense) kind() Kind  { return KindExpense }
func (Income) kind() Kind   { return KindIncome }
func (Transfer) kind() Kind { return KindTransfer }

type built struct {
	kind               Kind
	date               string
	item               string
	merchant           *string
	actual             *int64
	last               Prefill
	note               *string
	method             *PaymentMethod
	postings           []PostingRow
	snapshot           snapshot
	input              json.RawMessage
	rate               *Rate
	needsRate, pending bool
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
		ActualAmount:  b.actual,
		Input:         withMarketRate(b.input, b.rate),
		PendingFill:   b.pending,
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

func build(e Entry, u usable) (built, error) {
	use := &rateUse{}
	u.use = use
	b, err := buildEntry(e, u)
	if err != nil {
		return b, err
	}
	b.rate = u.rate
	b.needsRate, b.pending = use.needed, use.needed && u.rate == nil
	if b.pending {
		for i := range b.postings {
			b.postings[i].FxRate = nil
		}
	}
	return b, nil
}

type rateUse struct{ needed bool }

func (u usable) market() (Rate, bool) {
	if u.use != nil {
		u.use.needed = true
	}
	if u.rate == nil {
		return 0, false
	}
	return *u.rate, true
}

func buildEntry(e Entry, u usable) (built, error) {
	switch e := e.(type) {
	case Expense:
		return buildExpense(e, u)
	case Income:
		return buildIncome(e, u)
	case Transfer:
		return buildTransfer(e, u)
	case CashCount:
		return buildCashCount(e, u)
	case OpeningBalance:
		return buildOpening(e, u)
	default:
		return built{}, fmt.Errorf("不支援的交易內容：%T", e)
	}
}

func checkDate(date string) error {
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return inputError(CodeInvalidDate, "交易日必須是 YYYY-MM-DD 格式的日期")
	}
	return nil
}

type usable struct {
	Settings
	kept     map[string]bool
	rate     *Rate
	use      *rateUse
	state    *walkState
	openings func(accountID string) (string, bool)
}

func (u usable) paymentAccount(id string) (PaymentAccount, bool) {
	for _, a := range u.PaymentAccounts {
		if a.ID == id {
			return a, !a.Archived || u.kept[id] || u.state != nil
		}
	}
	return PaymentAccount{}, false
}

func (u usable) subcategoryArchived(s Subcategory) bool {
	if u.state != nil {
		return false
	}
	if s.Archived {
		return true
	}
	c, _ := find(u.Categories, func(c Category) bool { return c.ID == s.CategoryID })
	return c.Archived
}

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

func (u usable) checkTags(ids []string) ([]string, error) {
	var out []string
	for _, id := range ids {
		if slices.Contains(out, id) {
			continue
		}
		if _, ok := find(u.Tags, func(t Tag) bool { return t.ID == id }); !ok && u.state == nil {
			return nil, inputError(CodeInvalidTag, "找不到這個標籤")
		}
		out = append(out, id)
	}
	return out, nil
}

func withTags(s snapshot, ids []string) snapshot {
	if len(ids) > 0 {
		s["tagIds"] = ids
	}
	return s
}

type categorized struct {
	account     PaymentAccount
	subcategory Subcategory
	mode        EntryMode
}

func (c categorized) itemOf(item string) string {
	if item = strings.TrimSpace(item); item != "" {
		return item
	}
	return c.subcategory.Name
}

func checkCategorized(kind Kind, date string, amount int64, subcategoryID, accountID, merchantID string, method PaymentMethod, currency string, h usable) (categorized, error) {
	if err := checkDate(date); err != nil {
		return categorized{}, err
	}
	subcategory, err := h.checkSubcategory(kind, subcategoryID)
	if err != nil {
		return categorized{}, err
	}
	if _, ok := merchantOf(h.Settings, merchantID); merchantID != "" && !ok {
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
	if rule.Mode == ModeFxCost && amount < 0 {
		return categorized{}, negativeForeign(fmt.Sprintf("外幣帳戶「%s」上的金額", account.Name))
	}
	return categorized{account, subcategory, rule.Mode}, nil
}

func negativeForeign(what string) *InputError {
	return inputError(CodeNegativeForeignAmount, what+"不能是負數，因為換匯成本沒有負數的算法")
}

func atFxCost(currency string, postings []PostingRow) []PostingRow {
	for i := range postings {
		orig := postings[i].Amount
		postings[i].Amount, postings[i].OrigCurrency, postings[i].OrigAmount = 0, &currency, &orig
	}
	return postings
}

func atMarketRate(currency string, postings []PostingRow, u usable) []PostingRow {
	rate, ok := u.market()
	for i := range postings {
		p := &postings[i]
		orig := p.Amount
		p.Amount, p.OrigCurrency, p.OrigAmount, p.IsEstimate = 0, &currency, &orig, true
		if ok {
			v := atRate(orig, rate)
			p.Amount, p.FxRate = v.amount, v.rate
		}
	}
	return postings
}

func buildExpense(e Expense, h usable) (built, error) {
	c, err := checkCategorized(KindExpense, e.Date, e.Amount, e.SubcategoryID, e.PaymentAccountID, e.MerchantID, e.PaymentMethod, e.Currency, h)
	if err != nil {
		return built{}, err
	}
	paid := c.mode == ModePaid
	if paid && e.HomeAmount == 0 {
		return built{}, inputError(CodeInvalidHomeAmount, "用電子支付付外幣時要帶 App 顯示的實際台幣金額")
	}
	if !paid && e.HomeAmount != 0 {
		return built{}, inputError(CodeInvalidHomeAmount, "只有從台幣銀行帳戶用電子支付付外幣時才帶實際台幣金額")
	}
	if e.TagIDs, err = h.checkTags(e.TagIDs); err != nil {
		return built{}, err
	}
	e.Item, e.Note = c.itemOf(e.Item), strings.TrimSpace(e.Note)
	e.PaymentMethod = FitMethod(c.account.IsCash, e.PaymentMethod)
	method := e.PaymentMethod
	postings := []PostingRow{
		{SubcategoryID: &e.SubcategoryID, Amount: -Signed(KindExpense, e.Amount)},
		{PaymentAccountID: &e.PaymentAccountID, Amount: Signed(KindExpense, e.Amount)},
	}
	switch c.mode {
	case ModeFxCost:
		counted := h.counted(e.PaymentAccountID, e.Date)
		postings = h.spend(e.Currency, e.Amount, counted, atFxCost(e.Currency, postings), pair(1))
	case ModeEstimate:
		postings = atMarketRate(e.Currency, postings, h)
	case ModePaid:
		postings = []PostingRow{
			{SubcategoryID: &e.SubcategoryID, Amount: -Signed(KindExpense, e.HomeAmount), OrigCurrency: &e.Currency, OrigAmount: &e.Amount, FxRate: rateOf(e.HomeAmount, e.Amount)},
			{PaymentAccountID: &e.PaymentAccountID, Amount: Signed(KindExpense, e.HomeAmount)},
		}
	}
	return built{
		kind:     KindExpense,
		date:     e.Date,
		item:     e.Item,
		merchant: optional(e.MerchantID),
		last:     Prefill{SubcategoryID: e.SubcategoryID, PaymentAccountID: e.PaymentAccountID, Item: e.Item},
		note:     optional(e.Note),
		method:   &method,
		postings: postings,
		snapshot: expenseSnapshot(e),
		input:    encodeInput(e),
	}, nil
}

func buildIncome(e Income, h usable) (built, error) {
	c, err := checkCategorized(KindIncome, e.Date, e.Amount, e.SubcategoryID, e.PaymentAccountID, e.MerchantID, "", e.Currency, h)
	if err != nil {
		return built{}, err
	}
	if e.TagIDs, err = h.checkTags(e.TagIDs); err != nil {
		return built{}, err
	}
	e.Item, e.Note = c.itemOf(e.Item), strings.TrimSpace(e.Note)
	postings := []PostingRow{
		{PaymentAccountID: &e.PaymentAccountID, Amount: Signed(KindIncome, e.Amount)},
		{SubcategoryID: &e.SubcategoryID, Amount: -Signed(KindIncome, e.Amount)},
	}
	switch c.mode {
	case ModeFxCost:
		counted := h.counted(e.PaymentAccountID, e.Date)
		postings = h.receive(e.Currency, e.Amount, counted, atFxCost(e.Currency, postings), pair(0))
	case ModeEstimate:
		postings = atMarketRate(e.Currency, postings, h)
	}
	return built{
		kind:     KindIncome,
		date:     e.Date,
		item:     e.Item,
		merchant: optional(e.MerchantID),
		last:     Prefill{SubcategoryID: e.SubcategoryID, PaymentAccountID: e.PaymentAccountID, Item: e.Item},
		note:     optional(e.Note),
		postings: postings,
		snapshot: incomeSnapshot(e),
		input:    encodeInput(e),
	}, nil
}

func buildTransfer(e Transfer, h usable) (built, error) {
	if err := checkDate(e.Date); err != nil {
		return built{}, err
	}
	if e.MerchantID != "" {
		return built{}, inputError(CodeInvalidMerchant, "轉帳和兌換沒有店家")
	}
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
	if rule.Mode != ModeExchange && e.ToAmount != 0 {
		return built{}, inputError(CodeInvalidToAmount, "幣別相同的轉帳沒有換到的金額")
	}
	if rule.Mode == ModeMoved && e.Amount < 0 {
		return built{}, negativeForeign(from.Currency + " 帳戶之間轉帳的金額")
	}
	if rule.Mode == ModeExchange && (e.Amount < 0 || e.ToAmount < 0) {
		return built{}, negativeForeign("兌換的金額")
	}
	if rule.Mode == ModeExchange && e.ToAmount == 0 {
		return built{}, inputError(CodeInvalidToAmount, fmt.Sprintf("轉出帳戶是 %s、轉入帳戶是 %s，兌換要帶換到的金額", from.Currency, to.Currency))
	}
	if e.TagIDs, err = h.checkTags(e.TagIDs); err != nil {
		return built{}, err
	}
	e.Item, e.Note = strings.TrimSpace(e.Item), strings.TrimSpace(e.Note)
	postings := []PostingRow{
		{PaymentAccountID: &e.ToAccountID, Amount: Signed(KindTransfer, e.Amount)},
		{PaymentAccountID: &e.FromAccountID, Amount: -Signed(KindTransfer, e.Amount)},
	}
	switch {
	case rule.Mode == ModeMoved:
		fromIn, toIn := h.counted(e.FromAccountID, e.Date), h.counted(e.ToAccountID, e.Date)
		postings = atFxCost(from.Currency, postings)
		switch {
		case fromIn && !toIn:
			postings = h.spend(from.Currency, e.Amount, true, postings, pair(1))
		case toIn && h.pool(from.Currency).balance <= 0:
			postings = h.await(from.Currency, e.Amount, !fromIn, postings)
		default:
			v := h.moved(from.Currency, e.Amount)
			pair(0)(postings, v)
			if toIn && !fromIn {
				h.addInflow(from.Currency, e.Amount, v.amount)
			}
		}
	case rule.Mode == ModeExchange && from.Currency == HomeCurrency:
		postings[0].OrigCurrency, postings[0].OrigAmount, postings[0].FxRate = &to.Currency, &e.ToAmount, rateOf(e.Amount, e.ToAmount)
		if h.inPool(e.ToAccountID, e.Date) {
			h.addInflow(to.Currency, e.ToAmount, e.Amount)
		}
	case rule.Mode == ModeExchange:
		if _, ok := find(h.Subcategories, func(s Subcategory) bool { return s.ID == FxGainLossID }); !ok {
			return built{}, fmt.Errorf("找不到系統子類別「匯兌損益」（%s）", FxGainLossID)
		}
		gainLoss, orig := FxGainLossID, -e.Amount
		counted := h.counted(e.FromAccountID, e.Date)
		postings = []PostingRow{
			{PaymentAccountID: &e.ToAccountID, Amount: e.ToAmount},
			{PaymentAccountID: &e.FromAccountID, OrigCurrency: &from.Currency, OrigAmount: &orig},
			{SubcategoryID: &gainLoss},
		}
		postings = h.spend(from.Currency, e.Amount, counted, postings, exchangedBack(e.ToAmount))
	}
	return built{
		kind:     KindTransfer,
		date:     e.Date,
		item:     e.Item,
		note:     optional(e.Note),
		postings: postings,
		snapshot: transferSnapshot(e),
		input:    encodeInput(e),
	}, nil
}

func exchangedBack(toAmount int64) setter {
	return func(postings []PostingRow, v fxValue) {
		postings[1].Amount, postings[1].FxRate, postings[1].IsEstimate = v.amount, v.rate, v.estimate
		postings[2].Amount = -(toAmount + v.amount)
	}
}

func transferSnapshot(e Transfer) snapshot {
	s := snapshot{
		"kind":          KindTransfer,
		"date":          e.Date,
		"item":          e.Item,
		"note":          optional(e.Note),
		"fromAccountId": e.FromAccountID,
		"toAccountId":   e.ToAccountID,
		"amount":        e.Amount,
	}
	if e.ToAmount != 0 {
		s["toAmount"] = e.ToAmount
	}
	return withTags(s, e.TagIDs)
}

func (b built) finalSnapshot(commit Commit, txID string) snapshot {
	if b.kind == KindTransfer || b.kind == KindOpeningBalance {
		return b.snapshot
	}
	var postings []PostingRow
	for _, p := range commit.Rows.Postings {
		if p.TxID == txID {
			postings = append(postings, p)
		}
	}
	return withHomeAmount(b.snapshot, postings)
}

func expenseSnapshot(e Expense) snapshot {
	return withTags(snapshot{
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
	}, e.TagIDs)
}

func incomeSnapshot(e Income) snapshot {
	return withTags(snapshot{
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
	}, e.TagIDs)
}
