package screen

import (
	"slices"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

type AccountForm struct {
	Name     string
	Currency string
	Kind     rules.AccountKind
	Icon     string
	Archived bool
	Opening  string
	Change   FormChange

	id        string
	sortOrder int
}

func (f *AccountForm) Editing() bool { return f.id != "" }

func (f *AccountForm) Currencies() []string {
	if f.Editing() {
		return []string{f.Currency}
	}
	return rules.Currencies
}

func (f *AccountForm) ChooseCurrency(code string) {
	if !f.Editing() && slices.Contains(rules.Currencies, code) {
		f.Currency = code
	}
}

func (f *AccountForm) Kinds() []rules.AccountKind {
	return []rules.AccountKind{rules.AccountCash, rules.AccountBank, rules.AccountICCard}
}

func (f *AccountForm) ChooseKind(kind rules.AccountKind) {
	if !f.Editing() && slices.Contains(f.Kinds(), kind) {
		f.Kind = kind
	}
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
	f := &AccountForm{Currency: rules.HomeCurrency, Kind: rules.AccountCash}
	if id != "" {
		s, ok := a.accountSummary(id)
		if !ok {
			return
		}
		p := s.Account
		f = &AccountForm{
			Name: p.Name, Currency: p.Currency, Kind: p.Kind, Icon: p.Icon, Archived: p.Archived,
			Opening: openingText(s), id: p.ID, sortOrder: p.SortOrder,
		}
	}
	a.AccountForm = f
}

func (a *App) AccountSave() (Submission, bool) {
	f := a.AccountForm
	if f == nil {
		return Submission{}, false
	}
	account := rules.PaymentAccount{
		ID: f.id, Name: f.Name, Kind: f.Kind, Currency: f.Currency, Icon: f.Icon, SortOrder: f.sortOrder, Archived: f.Archived,
	}
	if !f.Editing() {
		account.ID, account.SortOrder = NewID(), a.lastSortOrder()+1
		if account.Icon == "" {
			account.Icon = defaultIcon(account.Kind)
		}
	}
	return a.sendChange(&f.Change, rules.SavePaymentAccount{Account: account})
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
	p.Archived = archived
	return a.sendChange(&f.Change, rules.SavePaymentAccount{Account: p})
}
