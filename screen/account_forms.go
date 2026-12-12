package screen

import (
	"slices"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

type AccountForm struct {
	Name           string
	Currency       string
	Kind           rules.AccountKind
	Icon           string
	Archived       bool
	Opening        Calculator
	OpeningDate    string
	OpeningText    string
	SettlementID   string
	SettlementName string
	Change         FormChange

	id        string
	savedName string
	sortOrder int
	others    []rules.PaymentAccount
}

var kindNames = map[rules.AccountKind]string{
	rules.AccountCash: "現金", rules.AccountBank: "銀行", rules.AccountICCard: "電子票證", rules.AccountInvestment: "投資",
}

func KindName(k rules.AccountKind) string { return kindNames[k] }

func (f *AccountForm) KindName() string { return KindName(f.Kind) }

func OpeningLabel(k rules.AccountKind) string {
	if k == rules.AccountInvestment {
		return "期初的成本"
	}
	return "期初餘額"
}

func (f *AccountForm) Editing() bool { return f.id != "" }

func (f *AccountForm) Press(key CalcKey) { f.Opening.Press(key) }

func (f *AccountForm) Currencies() []string {
	if f.Editing() || f.Kind == rules.AccountInvestment {
		return []string{f.Currency}
	}
	return rules.Currencies
}

func (f *AccountForm) ChooseCurrency(code string) {
	if slices.Contains(f.Currencies(), code) {
		f.Currency = code
		f.Opening.Currency = code
	}
}

func (f *AccountForm) Kinds() []rules.AccountKind {
	return []rules.AccountKind{rules.AccountCash, rules.AccountBank, rules.AccountICCard, rules.AccountInvestment}
}

func (f *AccountForm) ChooseKind(kind rules.AccountKind) {
	if f.Editing() || !slices.Contains(f.Kinds(), kind) {
		return
	}
	f.Kind = kind
	if kind != rules.AccountInvestment {
		f.SettlementID, f.SettlementName = "", ""
	}
	if kind == rules.AccountInvestment {
		f.Currency, f.Opening.Currency = rules.HomeCurrency, rules.HomeCurrency
		if choices := f.SettlementChoices(); f.SettlementID == "" && len(choices) > 0 {
			f.ChooseSettlement(choices[0].ID)
		}
	}
}

func (f *AccountForm) SettlementChoices() []Choice {
	var out []Choice
	for _, p := range f.others {
		if p.Kind == rules.AccountBank && p.Currency == rules.HomeCurrency && !p.Archived {
			out = append(out, Choice{p.ID, p.Name})
		}
	}
	return out
}

func (f *AccountForm) ChooseSettlement(id string) {
	if f.Editing() {
		return
	}
	for _, c := range f.SettlementChoices() {
		if c.ID == id {
			f.SettlementID, f.SettlementName = c.ID, c.Name
		}
	}
}

func (f *AccountForm) NameTaken() bool {
	name := strings.TrimSpace(f.Name)
	return name != "" && slices.ContainsFunc(f.others, func(p rules.PaymentAccount) bool { return p.ID != f.id && p.Name == name })
}

func (f *AccountForm) CanSave() bool {
	name := strings.TrimSpace(f.Name)
	if name == "" || f.NameTaken() {
		return false
	}
	return !f.Editing() || name != f.savedName
}

func defaultIcon(kind rules.AccountKind) string {
	switch kind {
	case rules.AccountCash, rules.AccountICCard:
		return "wallet"
	case rules.AccountInvestment:
		return "trending-up"
	}
	return "landmark"
}

func (a *App) accountSummary(id string) (view.AccountSummary, bool) {
	all := allSummaries(a.accountsData)
	i := slices.IndexFunc(all, func(s view.AccountSummary) bool { return s.Account.ID == id })
	if i < 0 {
		return view.AccountSummary{}, false
	}
	return all[i], true
}

func (a *App) paymentAccounts() []rules.PaymentAccount {
	var out []rules.PaymentAccount
	for _, s := range allSummaries(a.accountsData) {
		out = append(out, s.Account)
	}
	return out
}

func (a *App) paymentAccount(id string) (rules.PaymentAccount, bool) {
	s, ok := a.accountSummary(id)
	return s.Account, ok
}

func (a *App) OpenAccountForm(id string) {
	f := &AccountForm{Currency: rules.HomeCurrency, Kind: rules.AccountCash, Opening: Calculator{Currency: rules.HomeCurrency}, OpeningDate: a.today, others: a.paymentAccounts()}
	if id != "" {
		s, ok := a.accountSummary(id)
		if !ok {
			return
		}
		p := s.Account
		f = &AccountForm{
			Name: p.Name, Currency: p.Currency, Kind: p.Kind, Icon: p.Icon, Archived: p.Archived, SettlementID: p.SettlementAccountID,
			id: p.ID, savedName: p.Name, sortOrder: p.SortOrder, others: f.others,
		}
		if settle, ok := a.paymentAccount(p.SettlementAccountID); ok {
			f.SettlementName = settle.Name
		}
		f.OpeningText = a.openingText(s)
	}
	a.AccountForm = f
}

func (a *App) openingText(s view.AccountSummary) string {
	if s.OpeningDate == "" {
		return noOpening
	}
	text := strings.ReplaceAll(s.OpeningDate, "-", "/")
	if amount, ok := a.openingAmount(s.Account); ok {
		text = FormatAmount(amount, s.Account.Currency) + "・" + text
	}
	return text
}

func (a *App) refreshOpeningText() {
	f := a.AccountForm
	if f == nil || !f.Editing() {
		return
	}
	if s, ok := a.accountSummary(f.id); ok {
		f.OpeningText = a.openingText(s)
	}
}

const noOpening = "還沒設定"

func (a *App) AccountSave(now time.Time) (Submission, bool) {
	f := a.AccountForm
	if f == nil {
		return Submission{}, false
	}
	if !f.Editing() && equalsWhereWaiting(&f.Opening) {
		return Submission{}, false
	}
	if f.NameTaken() {
		return a.changeFailed(&f.Change, "已有這個名稱")
	}
	account := rules.PaymentAccount{
		ID: f.id, Name: strings.TrimSpace(f.Name), Kind: f.Kind, Currency: f.Currency, Icon: f.Icon, SortOrder: f.sortOrder, Archived: f.Archived,
		SettlementAccountID: f.SettlementID,
	}
	if f.Editing() {
		return a.sendChanges(&f.Change, rules.SavePaymentAccount{Account: account})
	}
	if f.Kind == rules.AccountInvestment && f.SettlementID == "" {
		return a.changeFailed(&f.Change, "要先有沒有封存的台幣銀行帳戶，才能當交割帳戶")
	}
	amount, ok := settledAmount(f.Opening)
	if !ok {
		return a.changeFailed(&f.Change, "請輸入期初餘額")
	}
	account.ID, account.SortOrder = NewID(), a.lastSortOrder()+1
	if account.Icon == "" {
		account.Icon = defaultIcon(account.Kind)
	}
	opening := rules.OpeningBalance{Date: f.OpeningDate, PaymentAccountID: account.ID, Amount: amount}
	return a.sendChanges(&f.Change, rules.SavePaymentAccount{Account: account},
		rules.NewTransaction{TxID: rules.OpeningTxID(account.ID), Entry: opening, CreatedAt: now})
}

func (a *App) lastSortOrder() int {
	last := 0
	for _, s := range allSummaries(a.accountsData) {
		last = max(last, s.Account.SortOrder)
	}
	return last
}

func (a *App) AccountArchive(archived bool) (Submission, bool) {
	f := a.AccountForm
	if f == nil || !f.Editing() {
		return Submission{}, false
	}
	p, ok := a.paymentAccount(f.id)
	if !ok {
		return Submission{}, false
	}
	if settle, ok := a.paymentAccount(p.SettlementAccountID); ok && !archived && settle.Archived {
		return a.changeFailed(&f.Change, "交割帳戶「"+settle.Name+"」已封存，要先取消封存它")
	}
	p.Archived = archived
	return a.sendChanges(&f.Change, rules.SavePaymentAccount{Account: p})
}
