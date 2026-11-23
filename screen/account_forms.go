package screen

import (
	"slices"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

type AccountForm struct {
	Name     string
	Currency string
	IsCash   bool
	Icon     string
	Archived bool
	Opening  string
	Error    string
	Sending  bool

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

func (f *AccountForm) ChooseCash(isCash bool) {
	if !f.Editing() {
		f.IsCash = isCash
	}
}

func defaultIcon(isCash bool) string {
	if isCash {
		return "wallet"
	}
	return "landmark"
}

const needsOnline = "修改帳戶需要連線"

func (a *App) CanChangeAccounts() bool { return a.online }

func (a *App) paymentAccount(id string) (rules.PaymentAccount, bool) {
	i := slices.IndexFunc(a.accountsBase.PaymentAccounts, func(p rules.PaymentAccount) bool { return p.ID == id })
	if i < 0 {
		return rules.PaymentAccount{}, false
	}
	return a.accountsBase.PaymentAccounts[i], true
}

func (a *App) OpenAccountForm(id string) {
	if id == "" {
		a.AccountForm = &AccountForm{Currency: rules.HomeCurrency}
		return
	}
	p, ok := a.paymentAccount(id)
	if !ok {
		return
	}
	a.AccountForm = &AccountForm{
		Name: p.Name, Currency: p.Currency, IsCash: p.IsCash, Icon: p.Icon, Archived: p.Archived,
		Opening: openingText(p, a.accountsBase.Openings), id: p.ID, sortOrder: p.SortOrder,
	}
}

func (a *App) AccountSave() (syncer.Submission, bool) {
	f := a.AccountForm
	if f == nil {
		return syncer.Submission{}, false
	}
	account := rules.PaymentAccount{
		ID: f.id, Name: f.Name, Currency: f.Currency, IsCash: f.IsCash, Icon: f.Icon, SortOrder: f.sortOrder, Archived: f.Archived,
	}
	if !f.Editing() {
		account.ID, account.SortOrder = syncer.NewID(), a.lastSortOrder()+1
		if account.Icon == "" {
			account.Icon = defaultIcon(account.IsCash)
		}
	}
	return a.sendAccountChange(&f.Error, &f.Sending, rules.SavePaymentAccount{Account: account})
}

func (a *App) lastSortOrder() int {
	last := 0
	for _, p := range a.accountsBase.PaymentAccounts {
		last = max(last, p.SortOrder)
	}
	return last
}

func (a *App) AccountArchive(archived bool) (syncer.Submission, bool) {
	f := a.AccountForm
	if f == nil || !f.Editing() {
		return syncer.Submission{}, false
	}
	p, ok := a.paymentAccount(f.id)
	if !ok {
		return syncer.Submission{}, false
	}
	p.Archived = archived
	return a.sendAccountChange(&f.Error, &f.Sending, rules.SavePaymentAccount{Account: p})
}

func (a *App) sendAccountChange(problem *string, sending *bool, c rules.Change) (syncer.Submission, bool) {
	if !a.online {
		*problem = needsOnline
		return syncer.Submission{}, false
	}
	if *sending {
		return syncer.Submission{}, false
	}
	*problem, *sending = "", true
	sub := syncer.Submission{ID: syncer.NewID(), Changes: []rules.Change{c}}
	a.accountChange = sub.ID
	return sub, true
}

func (a *App) AccountChangeSent(id string, err error) {
	if id == "" || id != a.accountChange {
		return
	}
	a.accountChange = ""
	a.relogin(err)
	if err == nil {
		a.CloseAccountForms()
		a.Accounts.reopen()
		a.Home.reopen()
		a.EntrySettings.reopen()
		return
	}
	text := errorText(err)
	switch {
	case a.AccountForm != nil:
		a.AccountForm.Error, a.AccountForm.Sending = text, false
	case a.OpeningForm != nil:
		a.OpeningForm.Error, a.OpeningForm.Sending = text, false
	case a.CashCount != nil:
		a.CashCount.Error, a.CashCount.Sending = text, false
	}
}

func (a *App) CloseAccountForms() {
	a.AccountForm, a.OpeningForm, a.CashCount = nil, nil, nil
}
