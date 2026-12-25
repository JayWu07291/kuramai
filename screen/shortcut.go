package screen

import (
	"cmp"
	"math/big"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/JayWu07291/kuramai/rules"
)

var shortcutSchemes = []string{"kuramai", "kuramai-test"}

var shortcutAmountPattern = regexp.MustCompile(`^(\d+)(?:\.(\d+))?$`)

const shortcutAmountDigits = 9

type shortcut struct {
	accountKey string
	method     rules.PaymentMethod
}

func (a *App) OpenShortcut(raw, today string) bool {
	u, err := url.Parse(raw)
	if err != nil || !slices.Contains(shortcutSchemes, u.Scheme) || u.Host != "new" {
		return false
	}
	q := u.Query()
	e := newEntry(today, a.EntryState.Preferences.Peek())
	if k := rules.Kind(q.Get("kind")); k == rules.KindExpense || k == rules.KindIncome {
		e.Kind.Set(k)
	}
	if amount, ok := shortcutAmount(q.Get("amount")); ok {
		e.Amount.setShowing(e.Amount.Currency.Peek(), amount, false)
	}
	e.Item.Set(strings.TrimSpace(q.Get("item")))
	e.shortcut = &shortcut{accountKey: q.Get("account")}
	if m := shortcutMethod(q.Get("method")); slices.Contains(rules.PaymentMethods, m) {
		e.shortcut.method = m
	}
	a.openEntry(e)
	return true
}

func shortcutAmount(raw string) (int64, bool) {
	m := shortcutAmountPattern.FindStringSubmatch(raw)
	if m == nil {
		return 0, false
	}
	expr := cmp.Or(strings.TrimLeft(m[1], "0"), "0")
	if frac := strings.TrimRight(m[2], "0"); frac != "" {
		expr += "." + frac
	}
	if expr == "0" || len(strings.Replace(expr, ".", "", 1)) > shortcutAmountDigits {
		return 0, false
	}
	value, _ := new(big.Rat).SetString(expr)
	amount := roundToUnits(value).Int64()
	return amount, amount != 0
}

func (e *Entry) useShortcut() {
	s := e.shortcut
	if s == nil {
		return
	}
	accounts := e.accounts()
	i := slices.IndexFunc(accounts, func(a rules.PaymentAccount) bool { return a.Name == s.accountKey })
	if i < 0 {
		i = slices.IndexFunc(accounts, func(a rules.PaymentAccount) bool { return a.ID == s.accountKey })
	}
	if i < 0 && s.method == "" {
		return
	}
	if i >= 0 && accounts[i].ID != e.AccountID.Peek() {
		e.AccountID.Set(accounts[i].ID)
		e.Method.Set("")
	}
	if s.method != "" {
		e.Method.Set(s.method)
	}
	e.paymentChosen = true
	if i >= 0 {
		e.shortcut = nil
	}
	e.fitMethod()
	e.fit()
}

func shortcutMethod(raw string) rules.PaymentMethod {
	if raw == "transfer" {
		return rules.MethodRemit
	}
	return rules.PaymentMethod(raw)
}
