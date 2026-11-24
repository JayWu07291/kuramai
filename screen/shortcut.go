package screen

import (
	"net/url"
	"slices"
	"strings"

	"github.com/JayWu07291/kuramai/rules"
)

var shortcutSchemes = []string{"kuramai", "kuramai-test"}

type shortcut struct {
	account string
	method  rules.PaymentMethod
}

func (a *App) OpenShortcut(raw, today string) bool {
	u, err := url.Parse(raw)
	if err != nil || !slices.Contains(shortcutSchemes, u.Scheme) || u.Host != "new" {
		return false
	}
	q := u.Query()
	e := newEntry(today, a.Preferences)
	if k := rules.Kind(q.Get("kind")); k == rules.KindExpense || k == rules.KindIncome {
		e.Kind = k
	}
	e.Amount.Expr = shortcutAmount(q.Get("amount"))
	e.Item = strings.TrimSpace(q.Get("item"))
	e.shortcut = &shortcut{account: q.Get("account")}
	if m := rules.PaymentMethod(q.Get("method")); slices.Contains(rules.PaymentMethods, m) {
		e.shortcut.method = m
	}
	a.openEntry(e, nil)
	return true
}

func shortcutAmount(raw string) string {
	expr := ""
	for _, r := range raw {
		if r != '.' && (r < '0' || r > '9') {
			return ""
		}
		expr = rules.Press(expr, rules.CalcKey(string(r)))
	}
	if s := rules.Settle(expr, rules.HomeCurrency); expr != raw || s.Problem != "" {
		return ""
	}
	return expr
}

func (e *Entry) useShortcut() {
	s := e.shortcut
	accounts := e.accounts()
	if s == nil || len(accounts) == 0 {
		return
	}
	e.shortcut = nil
	i := slices.IndexFunc(accounts, func(a rules.PaymentAccount) bool { return a.Name == s.account })
	if i < 0 {
		i = slices.IndexFunc(accounts, func(a rules.PaymentAccount) bool { return a.ID == s.account })
	}
	if i >= 0 && accounts[i].ID != e.AccountID {
		e.AccountID, e.Method = accounts[i].ID, ""
	}
	if s.method != "" {
		e.Method = s.method
	}
	e.paymentChosen = i >= 0 || s.method != ""
}
