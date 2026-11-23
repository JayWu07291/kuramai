package screen

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

type ChangeState int

const (
	ChangeEditing ChangeState = iota
	ChangeSending
	ChangeFailed
)

type AccountChange struct {
	State ChangeState
	Error string

	id string
}

const needsOnline = "修改帳戶需要連線"

func (a *App) CanChangeAccounts() bool { return a.online }

func (a *App) openAccountChange() {
	if a.AccountChange.State != ChangeSending {
		a.AccountChange = AccountChange{}
	}
}

func (a *App) changeFailed(text string) (syncer.Submission, bool) {
	if a.AccountChange.State != ChangeSending {
		a.AccountChange = AccountChange{State: ChangeFailed, Error: text}
	}
	return syncer.Submission{}, false
}

func (a *App) sendAccountChange(c rules.Change) (syncer.Submission, bool) {
	switch {
	case !a.online:
		return a.changeFailed(needsOnline)
	case a.AccountChange.State == ChangeSending:
		return syncer.Submission{}, false
	}
	sub := syncer.Submission{ID: syncer.NewID(), Changes: []rules.Change{c}}
	a.AccountChange = AccountChange{State: ChangeSending, id: sub.ID}
	return sub, true
}

func (a *App) AccountChangeSent(id string, err error) {
	if a.AccountChange.State != ChangeSending || id != a.AccountChange.id {
		return
	}
	a.relogin(err)
	if err != nil {
		a.AccountChange = AccountChange{State: ChangeFailed, Error: errorText(err)}
		return
	}
	a.AccountChange = AccountChange{}
	a.CloseAccountForms()
	a.Accounts.reopen()
	a.Home.reopen()
	a.EntrySettings.reopen()
}

func (a *App) CloseAccountForms() {
	a.AccountForm, a.OpeningForm, a.CashCount = nil, nil, nil
	a.openAccountChange()
}

func newOrEdit(txID string, version int, e rules.Entry, now time.Time) rules.Change {
	if version == 0 {
		return rules.NewTransaction{TxID: txID, Entry: e, CreatedAt: now}
	}
	return rules.EditTransaction{TxID: txID, Entry: e, SeenVersion: version}
}

func parseAmount(text, currency string) (int64, bool) {
	text = strings.ReplaceAll(strings.TrimSpace(text), ",", "")
	text = strings.Replace(text, "−", "-", 1)
	negative := strings.HasPrefix(text, "-")
	whole, frac, dotted := strings.Cut(strings.TrimPrefix(text, "-"), ".")
	decimals := rules.DecimalsOf(currency)
	if !digitsOnly(whole) || dotted && (len(frac) == 0 || len(frac) > decimals || !digitsOnly(frac)) {
		return 0, false
	}
	scale := int64(1)
	if currency != rules.HomeCurrency {
		scale = 100
	}
	frac += strings.Repeat("0", 2-len(frac))
	n, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || n > math.MaxInt64/scale-1 {
		return 0, false
	}
	amount := n * scale
	if scale == 100 {
		cents, _ := strconv.ParseInt(frac, 10, 64)
		amount += cents
	}
	if negative {
		amount = -amount
	}
	return amount, true
}

func digitsOnly(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

func amountText(amount int64, currency string) string {
	sign := ""
	if amount < 0 {
		sign, amount = "-", -amount
	}
	if currency == rules.HomeCurrency {
		return sign + strconv.FormatInt(amount, 10)
	}
	s := sign + strconv.FormatInt(amount/100, 10)
	if cents := amount % 100; cents != 0 {
		s += "." + strings.TrimRight(strconv.FormatInt(100+cents, 10)[1:], "0")
	}
	return s
}
