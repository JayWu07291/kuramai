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

func (a *App) OpenShortcut(raw, today string) bool {
	u, err := url.Parse(raw)
	if err != nil || !slices.Contains(shortcutSchemes, u.Scheme) || u.Host != "new" {
		return false
	}
	q := u.Query()
	e := newEntry(today, a.EntryState.Preferences.Peek())
	amount, hasAmount := shortcutAmount(q.Get("amount"))
	if hasAmount {
		e.Amount.setShowing(rules.HomeCurrency, amount, false)
	}
	e.apply(func(m *entryFSM, _ entryFacts) {
		if k := rules.Kind(q.Get("kind")); k == rules.KindExpense || k == rules.KindIncome {
			m.kind = k
		}
		if hasAmount {
			m.amount = srcShortcut
		}
		if item := strings.TrimSpace(q.Get("item")); item != "" {
			m.item = layer2Slot[string]{item, srcShortcut}
		}
		if method := shortcutMethod(q.Get("method")); slices.Contains(rules.PaymentMethods, method) {
			m.method = layer2Slot[rules.PaymentMethod]{method, srcShortcut}
		}
		m.shortcutAccount = q.Get("account")
	})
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

func shortcutMethod(raw string) rules.PaymentMethod {
	if raw == "transfer" {
		return rules.MethodRemit
	}
	return rules.PaymentMethod(raw)
}
