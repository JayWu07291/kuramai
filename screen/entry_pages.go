package screen

import (
	"fmt"
	"slices"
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
	for _, a := range e.accounts() {
		out = append(out, AccountChoice{ID: a.ID, Name: a.Name, Kind: a.Kind, Currency: a.Currency})
	}
	return out
}

func (e *Entry) ChooseDate(date string) {
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return
	}
	e.Date = date
	e.fillSecond()
}

func (e *Entry) DateTitle() string { return DateTitle(e.Date, e.today) }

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
	p := rules.MerchantPrefill(id, e.settings)
	name := ""
	if i := slices.IndexFunc(e.settings.Subcategories, func(s rules.Subcategory) bool { return s.ID == p.SubcategoryID }); i >= 0 {
		name = e.settings.Subcategories[i].Name
	}
	switch {
	case name != "" && p.Item != "":
		return "上次：" + name + "・" + p.Item
	case name != "":
		return "上次：" + name
	case p.Item != "":
		return "上次：" + p.Item
	}
	return ""
}

func (e *Entry) lastUseNote(c rules.ItemChoice) string {
	if !c.Used {
		return ""
	}
	note := "上次 " + FormatAmount(c.Amount, c.Currency)
	if i := slices.IndexFunc(e.settings.PaymentAccounts, func(a rules.PaymentAccount) bool { return a.ID == c.PaymentAccountID }); i >= 0 {
		note += "・" + e.settings.PaymentAccounts[i].Name
	}
	return note
}
