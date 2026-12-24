package screen

import (
	"slices"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

type AccountForm struct {
	Name           *ui.Signal[string]
	Currency       *ui.Signal[string]
	Kind           *ui.Signal[rules.AccountKind]
	Icon           *ui.Signal[string]
	Archived       *ui.Signal[bool]
	Opening        *Calculator
	OpeningDate    *ui.Signal[string]
	OpeningText    *ui.Signal[string]
	SettlementID   *ui.Signal[string]
	SettlementName *ui.Signal[string]
	Change         *ui.Signal[FormChange]

	id        string
	savedName string
	sortOrder int
	others    []rules.PaymentAccount
}

var kindNames = map[rules.AccountKind]string{
	rules.AccountCash: "現金", rules.AccountBank: "銀行", rules.AccountICCard: "電子票證", rules.AccountInvestment: "投資",
}

func KindName(k rules.AccountKind) string { return kindNames[k] }

func (f *AccountForm) KindName() string { return KindName(f.Kind.Get()) }

func OpeningLabel(k rules.AccountKind) string {
	if k == rules.AccountInvestment {
		return "期初的成本"
	}
	return "期初餘額"
}

func (f *AccountForm) Editing() bool { return f.id != "" }

func (f *AccountForm) Press(key CalcKey) { f.Opening.Press(key) }

func (f *AccountForm) Currencies() []string {
	if f.Editing() || f.Kind.Get() == rules.AccountInvestment {
		return []string{f.Currency.Get()}
	}
	return rules.Currencies
}

func (f *AccountForm) ChooseCurrency(code string) {
	if slices.Contains(f.Currencies(), code) {
		f.Currency.Set(code)
		f.Opening.Currency.Set(code)
	}
}

func (f *AccountForm) Kinds() []rules.AccountKind {
	return []rules.AccountKind{rules.AccountCash, rules.AccountBank, rules.AccountICCard, rules.AccountInvestment}
}

func (f *AccountForm) ChooseKind(kind rules.AccountKind) {
	if f.Editing() || !slices.Contains(f.Kinds(), kind) {
		return
	}
	f.Kind.Set(kind)
	if kind != rules.AccountInvestment {
		f.SettlementID.Set("")
		f.SettlementName.Set("")
	}
	if kind == rules.AccountInvestment {
		f.Currency.Set(rules.HomeCurrency)
		f.Opening.Currency.Set(rules.HomeCurrency)
		if choices := f.SettlementChoices(); f.SettlementID.Peek() == "" && len(choices) > 0 {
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
			f.SettlementID.Set(c.ID)
			f.SettlementName.Set(c.Name)
		}
	}
}

func (f *AccountForm) NameTaken() bool {
	name := strings.TrimSpace(f.Name.Get())
	return name != "" && slices.ContainsFunc(f.others, func(p rules.PaymentAccount) bool { return p.ID != f.id && p.Name == name })
}

func (f *AccountForm) CanSave() bool {
	name := strings.TrimSpace(f.Name.Get())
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
	all := allSummaries(a.AccountsState.accountsData.Peek())
	i := slices.IndexFunc(all, func(s view.AccountSummary) bool { return s.Account.ID == id })
	if i < 0 {
		return view.AccountSummary{}, false
	}
	return all[i], true
}

func (a *App) paymentAccounts() []rules.PaymentAccount {
	var out []rules.PaymentAccount
	for _, s := range allSummaries(a.AccountsState.accountsData.Peek()) {
		out = append(out, s.Account)
	}
	return out
}

func (a *App) paymentAccount(id string) (rules.PaymentAccount, bool) {
	s, ok := a.accountSummary(id)
	return s.Account, ok
}

func (a *App) OpenAccountForm(id string) {
	others := a.paymentAccounts()
	f := &AccountForm{
		Name:           ui.NewSignal(""),
		Currency:       ui.NewSignal(rules.HomeCurrency),
		Kind:           ui.NewSignal(rules.AccountCash),
		Icon:           ui.NewSignal(""),
		Archived:       ui.NewSignal(false),
		Opening:        newCalculator(rules.HomeCurrency),
		OpeningDate:    ui.NewSignal(a.today.Peek()),
		OpeningText:    ui.NewSignal(""),
		SettlementID:   ui.NewSignal(""),
		SettlementName: ui.NewSignal(""),
		Change:         ui.NewSignal(FormChange{}),
		others:         others,
	}
	if id != "" {
		s, ok := a.accountSummary(id)
		if !ok {
			return
		}
		p := s.Account
		settleName := ""
		if settle, ok := a.paymentAccount(p.SettlementAccountID); ok {
			settleName = settle.Name
		}
		f = &AccountForm{
			Name:           ui.NewSignal(p.Name),
			Currency:       ui.NewSignal(p.Currency),
			Kind:           ui.NewSignal(p.Kind),
			Icon:           ui.NewSignal(p.Icon),
			Archived:       ui.NewSignal(p.Archived),
			Opening:        newCalculator(p.Currency),
			OpeningDate:    ui.NewSignal(""),
			OpeningText:    ui.NewSignal(a.openingText(s)),
			SettlementID:   ui.NewSignal(p.SettlementAccountID),
			SettlementName: ui.NewSignal(settleName),
			Change:         ui.NewSignal(FormChange{}),
			id:             p.ID,
			savedName:      p.Name,
			sortOrder:      p.SortOrder,
			others:         others,
		}
	}
	a.AccountsState.AccountForm.Set(f)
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
	f := a.AccountsState.AccountForm.Peek()
	if f == nil || !f.Editing() {
		return
	}
	if s, ok := a.accountSummary(f.id); ok {
		f.OpeningText.Set(a.openingText(s))
	}
}

const noOpening = "還沒設定"

func (a *App) AccountSave(now time.Time) (Submission, bool) {
	f := a.AccountsState.AccountForm.Peek()
	if f == nil {
		return Submission{}, false
	}
	if !f.Editing() && equalsWhereWaiting(f.Opening) {
		return Submission{}, false
	}
	if f.NameTaken() {
		return a.changeFailed(f.Change, "已有這個名稱")
	}
	account := rules.PaymentAccount{
		ID: f.id, Name: strings.TrimSpace(f.Name.Peek()), Kind: f.Kind.Peek(), Currency: f.Currency.Peek(), Icon: f.Icon.Peek(), SortOrder: f.sortOrder, Archived: f.Archived.Peek(),
		SettlementAccountID: f.SettlementID.Peek(),
	}
	if f.Editing() {
		return a.sendChanges(f.Change, rules.SavePaymentAccount{Account: account})
	}
	if f.Kind.Peek() == rules.AccountInvestment && f.SettlementID.Peek() == "" {
		return a.changeFailed(f.Change, "要先有沒有封存的台幣銀行帳戶，才能當交割帳戶")
	}
	amount, ok := settledAmount(f.Opening)
	if !ok {
		return a.changeFailed(f.Change, "請輸入期初餘額")
	}
	account.ID, account.SortOrder = NewID(), a.lastSortOrder()+1
	if account.Icon == "" {
		account.Icon = defaultIcon(account.Kind)
	}
	opening := rules.OpeningBalance{Date: f.OpeningDate.Peek(), PaymentAccountID: account.ID, Amount: amount}
	return a.sendChanges(f.Change, rules.SavePaymentAccount{Account: account},
		rules.NewTransaction{TxID: rules.OpeningTxID(account.ID), Entry: opening, CreatedAt: now})
}

func (a *App) lastSortOrder() int {
	last := 0
	for _, s := range allSummaries(a.AccountsState.accountsData.Peek()) {
		last = max(last, s.Account.SortOrder)
	}
	return last
}

func (a *App) AccountArchive(archived bool) (Submission, bool) {
	f := a.AccountsState.AccountForm.Peek()
	if f == nil || !f.Editing() {
		return Submission{}, false
	}
	p, ok := a.paymentAccount(f.id)
	if !ok {
		return Submission{}, false
	}
	if settle, ok := a.paymentAccount(p.SettlementAccountID); ok && !archived && settle.Archived {
		return a.changeFailed(f.Change, "交割帳戶「"+settle.Name+"」已封存，要先取消封存它")
	}
	p.Archived = archived
	return a.sendChanges(f.Change, rules.SavePaymentAccount{Account: p})
}
