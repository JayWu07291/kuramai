package rules

import (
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
	ID                  string
	Name                string
	Kind                AccountKind
	Currency            string
	SettlementAccountID string
	Icon                string
	SortOrder           int
	Archived            bool
}

type Subcategory struct {
	ID         string
	CategoryID string
	Kind       Kind
	Name       string
	Icon       string
	Swatch     int
	SortOrder  int
	IsSystem   bool
	Archived   bool
}

type Entry interface {
	kind() Kind
}

type Expense struct {
	Date              string
	Item              string
	MerchantID        string
	Note              string
	SubcategoryID     string
	PaymentAccountID  string
	PaymentMethod     PaymentMethod
	Amount            int64
	Currency          string
	HomeAmount        int64
	SettledHomeAmount *int64
	TagIDs            []string
}

type Income struct {
	Date              string
	Item              string
	MerchantID        string
	Note              string
	SubcategoryID     string
	PaymentAccountID  string
	Amount            int64
	Currency          string
	SettledHomeAmount *int64
	TagIDs            []string
}

type Transfer struct {
	Date          string
	Item          string
	Note          string
	FromAccountID string
	ToAccountID   string
	Amount        int64
	ToAmount      int64
	TagIDs        []string
}

func (Expense) kind() Kind  { return KindExpense }
func (Income) kind() Kind   { return KindIncome }
func (Transfer) kind() Kind { return KindTransfer }

type built struct {
	row  TransactionRow
	last Prefill
}

type usable struct {
	Settings
	kept   map[string]bool
	rate   *Rate
	book   int64
	replay bool
}

func (u usable) convert(orig int64) (int64, bool) {
	if u.rate == nil {
		return 0, false
	}
	return MulRate(orig, *u.rate), true
}

func build(e Entry, u usable) (built, error) {
	switch e := e.(type) {
	case Expense:
		return buildCategorized(KindExpense, e.Date, e.Item, e.MerchantID, e.Note, e.SubcategoryID, e.PaymentAccountID, e.PaymentMethod, e.Amount, e.Currency, e.HomeAmount, e.SettledHomeAmount, e.TagIDs, u)
	case Income:
		return buildCategorized(KindIncome, e.Date, e.Item, e.MerchantID, e.Note, e.SubcategoryID, e.PaymentAccountID, "", e.Amount, e.Currency, 0, e.SettledHomeAmount, e.TagIDs, u)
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

func checkDate(date, what string) error {
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return inputError(CodeInvalidDate, what+"必須是 YYYY-MM-DD 格式的日期")
	}
	return nil
}

func (u usable) paymentAccount(id string) (PaymentAccount, bool) {
	for _, a := range u.PaymentAccounts {
		if a.ID == id {
			return a, !a.Archived || u.kept[id] || u.replay
		}
	}
	return PaymentAccount{}, false
}

func (u usable) subcategoryArchived(s Subcategory) bool {
	if u.replay {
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
	return Subcategory{}, inputError(CodeInvalidSubcategory, kindLabel(kind)+"必須記在一個"+kindLabel(kind)+"子類別上")
}

func (u usable) checkTags(ids []string) ([]string, error) {
	var out []string
	for _, id := range ids {
		if slices.Contains(out, id) {
			continue
		}
		if _, ok := find(u.Tags, func(t Tag) bool { return t.ID == id }); !ok && !u.replay {
			return nil, inputError(CodeInvalidTag, "找不到這個標籤")
		}
		out = append(out, id)
	}
	return out, nil
}

func (u usable) systemSubcategory(id, name string) error {
	if _, ok := find(u.Subcategories, func(s Subcategory) bool { return s.ID == id }); !ok {
		return fmt.Errorf("找不到系統子類別「%s」（%s）", name, id)
	}
	return nil
}

func buildCategorized(kind Kind, date, item, merchantID, note, subcategoryID, accountID string, method PaymentMethod, amount int64, currency string, homeAmount int64, settledHome *int64, tags []string, u usable) (built, error) {
	if err := checkDate(date, "交易日"); err != nil {
		return built{}, err
	}
	sub, err := u.checkSubcategory(kind, subcategoryID)
	if err != nil {
		return built{}, err
	}
	if _, ok := merchantOf(u.Settings, merchantID); merchantID != "" && !ok {
		return built{}, inputError(CodeInvalidMerchant, "找不到這個店家")
	}
	account, ok := u.paymentAccount(accountID)
	if !ok {
		return built{}, inputError(CodeInvalidPaymentAccount, "必須選擇一個付款帳戶")
	}
	rule, err := CategorizedRule(kind, account, method, currency)
	if err != nil {
		return built{}, err
	}
	paid := rule.Mode == ModePaid
	if paid && homeAmount == 0 {
		return built{}, inputError(CodeInvalidHomeAmount, "用電子支付付外幣時要帶實際扣款的台幣金額")
	}
	if !paid && homeAmount != 0 {
		return built{}, inputError(CodeInvalidHomeAmount, "只有從台幣銀行帳戶用電子支付付外幣時才帶實際扣款的台幣金額")
	}
	if settledHome != nil && rule.Mode != ModeEstimate {
		return built{}, inputError(CodeInvalidHomeAmount, "只有台幣帳戶上的外幣估算交易才能帶核銷後的實際台幣金額")
	}
	if tags, err = u.checkTags(tags); err != nil {
		return built{}, err
	}
	if item = strings.TrimSpace(item); item == "" {
		item = sub.Name
	}
	row := TransactionRow{
		Kind: kind, Date: date, Item: item, SubcategoryID: &sub.ID, AccountID: account.ID,
		MerchantID: optional(merchantID), Note: optional(strings.TrimSpace(note)),
		OrigCurrency: currency, OrigAmount: amount, TagIDs: tags,
	}
	if kind == KindExpense {
		m := FitMethod(account.Kind, method)
		row.PaymentMethod = &m
	}
	sign := Signed(kind, 1)
	switch rule.Mode {
	case ModeHome:
		row.AccountDelta, row.SubcatAmount = sign*amount, amount
	case ModePaid:
		row.AccountDelta, row.SubcatAmount, row.MarketRate = sign*homeAmount, homeAmount, u.rate
	case ModeEstimate:
		if settledHome != nil {
			row.AccountDelta, row.SubcatAmount, row.MarketRate = sign*(*settledHome), *settledHome, u.rate
			break
		}
		home, ok := u.convert(amount)
		row.AccountDelta, row.SubcatAmount, row.MarketRate = sign*home, home, u.rate
		row.IsEstimate, row.PendingFill = true, !ok
	case ModeForeignAccount:
		home, ok := u.convert(amount)
		row.AccountDelta, row.SubcatAmount, row.MarketRate, row.PendingFill = sign*amount, home, u.rate, !ok
	}
	return built{row: row, last: Prefill{SubcategoryID: sub.ID, PaymentAccountID: account.ID, Item: item}}, nil
}

func buildTransfer(e Transfer, u usable) (built, error) {
	if err := checkDate(e.Date, "交易日"); err != nil {
		return built{}, err
	}
	if e.FromAccountID == e.ToAccountID {
		return built{}, sameAccount()
	}
	from, okFrom := u.paymentAccount(e.FromAccountID)
	to, okTo := u.paymentAccount(e.ToAccountID)
	if !okFrom || !okTo {
		return built{}, inputError(CodeInvalidPaymentAccount, "轉出和轉入都必須是付款帳戶")
	}
	rule, err := TransferRule(from, to)
	if err != nil {
		return built{}, err
	}
	if rule.Mode != ModeExchange && rule.Mode != ModeInvestSell && e.ToAmount != 0 {
		return built{}, inputError(CodeInvalidToAmount, "幣別相同的轉帳沒有換到的金額")
	}
	if rule.Mode == ModeExchange && e.ToAmount == 0 {
		return built{}, inputError(CodeInvalidToAmount, fmt.Sprintf("轉出帳戶是 %s、轉入帳戶是 %s，兌換要帶不是 0 的換到金額", from.Currency, to.Currency))
	}
	tags, err := u.checkTags(e.TagIDs)
	if err != nil {
		return built{}, err
	}
	row := TransactionRow{
		Kind: KindTransfer, Date: e.Date, Item: strings.TrimSpace(e.Item), Note: optional(strings.TrimSpace(e.Note)),
		AccountID: from.ID, ToAccountID: &to.ID, OrigCurrency: from.Currency, OrigAmount: e.Amount,
		AccountDelta: -Signed(KindTransfer, e.Amount), TagIDs: tags,
	}
	if rule.Mode == ModeInvestSell {
		return buildSale(e, row, u)
	}
	if rule.Mode == ModeInvestBuy {
		if err := checkBuy(e); err != nil {
			return built{}, err
		}
	}
	if rule.Mode != ModeExchange {
		in := Signed(KindTransfer, e.Amount)
		row.ToAccountDelta = &in
		return built{row: row}, nil
	}
	if err := u.systemSubcategory(FxGainLossID, "匯兌損益"); err != nil {
		return built{}, err
	}
	gainLoss, toCurrency, toAmount := FxGainLossID, to.Currency, e.ToAmount
	row.SubcategoryID, row.ToOrigCurrency, row.ToOrigAmount, row.ToAccountDelta = &gainLoss, &toCurrency, &toAmount, &toAmount
	row.MarketRate = u.rate
	if from.Currency == HomeCurrency {
		if home, ok := u.convert(e.ToAmount); ok {
			row.SubcatAmount = e.Amount - home
		} else {
			row.PendingFill = true
		}
	} else if home, ok := u.convert(e.Amount); ok {
		row.SubcatAmount = home - e.ToAmount
	} else {
		row.PendingFill = true
	}
	return built{row: row}, nil
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}
