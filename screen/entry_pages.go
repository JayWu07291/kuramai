package screen

import (
	"fmt"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

type AccountChoice struct {
	ID, Name string
	Kind     rules.AccountKind
	Currency string
}

func (e *Entry) PayAccounts() []AccountChoice {
	var out []AccountChoice
	kind := e.Kind.Get()
	for _, a := range e.accounts() {
		if payable(kind, a) {
			out = append(out, AccountChoice{ID: a.ID, Name: a.Name, Kind: a.Kind, Currency: a.Currency})
		}
	}
	return out
}

func (e *Entry) ChooseDate(date string) {
	if e.isSending() {
		return
	}
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return
	}
	e.Date.Set(date)
	e.refresh()
}

func (e *Entry) DateTitle() string { return DateTitle(e.Date.Get(), e.today) }

func DateTitle(date, today string) string {
	t, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}
	title := fmt.Sprintf("%d/%02d/%02d 星期%s", t.Year(), int(t.Month()), t.Day(), weekdays[t.Weekday()])
	if date == today {
		title = "今日 " + title
	}
	return title
}

func ShiftDay(date string, days int) string {
	t, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}
	return t.AddDate(0, 0, days).Format(time.DateOnly)
}

func (e *Entry) MerchantNote(id string) string {
	f := e.facts()
	m := e.fsm.Get()
	m.absorb(f, e.Item.Get(), e.MerchantID.Get(), e.ToAccountID.Get())
	m.chooseMerchant(id, f)
	m.settle(f)
	fill := m.merchantFill()
	_, pays := f.payable(m.kind, fill.PaymentAccountID)
	if !pays && fill.Item == "" && !f.offersSubcategory(m.kind, fill.SubcategoryID) {
		return ""
	}
	r := m.resolve(f)
	var parts []string
	subcategory := ""
	if r.subcategorySrc == srcPrefillMerchant {
		sub, _ := subcategoryIn(f.settings, r.subcategoryID)
		subcategory = sub.Name
		parts = append(parts, subcategory)
	}
	account, _ := f.account(r.accountID)
	if r.accountSrc == srcPrefillMerchant {
		parts = append(parts, account.Name)
	}
	if r.methodSrc == srcPrefillMerchant && m.kind == rules.KindExpense && len(rules.AllowedMethods(account.Kind)) > 1 {
		parts = append(parts, r.method.Label())
	}
	if r.itemSrc == srcPrefillMerchant && r.item != subcategory {
		parts = append(parts, r.item)
	}
	if len(parts) == 0 {
		return "保留已選欄位"
	}
	return "帶入：" + strings.Join(parts, "・")
}

func (e *Entry) lastUseNote(c rules.ItemChoice) string {
	if !c.Used {
		return ""
	}
	note := "上次 " + FormatAmount(c.Amount, c.Currency)
	if a, ok := paymentAccountIn(e.settings.Get(), c.PaymentAccountID); ok {
		note += "・" + a.Name
	}
	return note
}
