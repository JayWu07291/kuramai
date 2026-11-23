package rules

import (
	"cmp"
	"slices"
	"time"
)

const (
	frequentDays  = 90
	frequentLimit = 5
)

type ItemUse struct {
	Item                 string         `json:"item"`
	LastDate             *string        `json:"last_date"`
	Count                int            `json:"count"`
	LastCreatedAt        *string        `json:"last_created_at"`
	LastAmount           *int64         `json:"last_amount"`
	LastCurrency         *string        `json:"last_currency"`
	LastPaymentAccountID *string        `json:"last_payment_account_id"`
	LastPaymentMethod    *PaymentMethod `json:"last_payment_method"`
	Hidden               bool           `json:"hidden"`
}

type LastPayment struct {
	PaymentAccountID string        `json:"payment_account_id"`
	PaymentMethod    PaymentMethod `json:"payment_method,omitempty"`
}

type LastPayments struct {
	Expense *LastPayment `json:"expense"`
	Income  *LastPayment `json:"income"`
}

type ItemUsage struct {
	Items       []ItemUse    `json:"items"`
	LastPayment LastPayments `json:"last_payment"`
}

type ItemChoice struct {
	Item             string
	Hidden           bool
	Used             bool
	Amount           int64
	Currency         string
	PaymentAccountID string
	PaymentMethod    PaymentMethod
}

type ItemChoices struct {
	Frequent []ItemChoice
	More     []ItemChoice
	Default  LastPayment
}

func UsageSince(today string) string {
	d, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return today
	}
	return d.AddDate(0, 0, 1-frequentDays).Format(time.DateOnly)
}

func ItemChoicesOf(u ItemUsage, today string, sub Subcategory, accounts []PaymentAccount) ItemChoices {
	global := u.LastPayment.Expense
	if sub.Kind == KindIncome {
		global = u.LastPayment.Income
	}
	p := payer{kind: sub.Kind, accounts: accounts}
	fallback := p.global(global)
	uses := slices.Clone(u.Items)
	slices.SortStableFunc(uses, byUse)
	since := UsageSince(today)
	out := ItemChoices{Frequent: []ItemChoice{}, More: []ItemChoice{}, Default: fallback}
	for _, x := range uses {
		c := ItemChoice{Item: x.Item, Hidden: x.Hidden, Used: x.LastCreatedAt != nil}
		c.PaymentAccountID, c.PaymentMethod = fallback.PaymentAccountID, fallback.PaymentMethod
		if c.Used {
			c.Amount, c.Currency = deref(x.LastAmount), deref(x.LastCurrency)
			if last, ok := p.usable(LastPayment{PaymentAccountID: deref(x.LastPaymentAccountID), PaymentMethod: deref(x.LastPaymentMethod)}); ok {
				c.PaymentAccountID, c.PaymentMethod = last.PaymentAccountID, last.PaymentMethod
			}
		}
		out.More = append(out.More, c)
		recent := x.LastDate != nil && *x.LastDate >= since
		if recent && !x.Hidden && x.Item != sub.Name && len(out.Frequent) < frequentLimit {
			out.Frequent = append(out.Frequent, c)
		}
	}
	return out
}

func byUse(a, b ItemUse) int {
	return cmp.Or(
		cmp.Compare(b.Count, a.Count),
		compareLater(a.LastCreatedAt, b.LastCreatedAt),
		cmp.Compare(a.Item, b.Item),
	)
}

func compareLater(a, b *string) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}
	return cmp.Compare(*b, *a)
}

type payer struct {
	kind     Kind
	accounts []PaymentAccount
}

func (p payer) usable(last LastPayment) (LastPayment, bool) {
	i := slices.IndexFunc(p.accounts, func(a PaymentAccount) bool { return a.ID == last.PaymentAccountID && !a.Archived })
	if i < 0 {
		return LastPayment{}, false
	}
	return p.fitted(p.accounts[i], last.PaymentMethod), true
}

func (p payer) fitted(a PaymentAccount, method PaymentMethod) LastPayment {
	if p.kind == KindIncome {
		return LastPayment{PaymentAccountID: a.ID}
	}
	return LastPayment{PaymentAccountID: a.ID, PaymentMethod: FitMethod(a.IsCash, method)}
}

func (p payer) global(last *LastPayment) LastPayment {
	var method PaymentMethod
	if last != nil {
		if got, ok := p.usable(*last); ok {
			return got
		}
		method = last.PaymentMethod
	}
	open := slices.DeleteFunc(slices.Clone(p.accounts), func(a PaymentAccount) bool { return a.Archived })
	if len(open) == 0 {
		return LastPayment{}
	}
	first := slices.MinFunc(open, func(a, b PaymentAccount) int {
		return cmp.Or(cmp.Compare(a.SortOrder, b.SortOrder), cmp.Compare(a.ID, b.ID))
	})
	return p.fitted(first, method)
}
