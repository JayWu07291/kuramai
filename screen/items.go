package screen

import (
	"slices"
	"strings"

	"github.com/JayWu07291/kuramai/rules"
)

type ItemRow struct {
	Item   string
	Label  string
	Detail string
}

func (e *Entry) ItemsWanted() (subcategoryID string, ok bool) {
	if e.SubcategoryID == "" || e.Kind == rules.KindTransfer {
		return "", false
	}
	return e.SubcategoryID, e.itemsFor != e.SubcategoryID
}

func (e *Entry) subcategory() (rules.Subcategory, bool) {
	i := slices.IndexFunc(e.settings.Subcategories, func(s rules.Subcategory) bool { return s.ID == e.SubcategoryID })
	if i < 0 {
		return rules.Subcategory{}, false
	}
	return e.settings.Subcategories[i], true
}

func (e *Entry) itemChoices() (rules.ItemChoices, bool) {
	sub, ok := e.subcategory()
	if !ok || e.itemsFor != sub.ID || !e.ItemsReady {
		return rules.ItemChoices{}, false
	}
	return rules.ItemChoicesOf(e.Items, sub, e.settings.PaymentAccounts), true
}

func (e *Entry) FrequentItems() []ItemRow {
	choices, _ := e.itemChoices()
	var out []ItemRow
	for _, c := range choices.Items {
		out = append(out, ItemRow{Item: c.Item, Label: c.Item, Detail: e.lastUseNote(c)})
	}
	return out
}

func (e *Entry) SearchItems(query string) []ItemRow {
	query = strings.ToLower(strings.TrimSpace(query))
	return slices.DeleteFunc(e.FrequentItems(), func(r ItemRow) bool {
		return !strings.Contains(strings.ToLower(r.Item), query)
	})
}

func (e *Entry) ChooseItem(item string) {
	e.Item, e.prefilledItem = item, ""
	e.dropLastAmount()
	if item == "" || e.Editing() {
		return
	}
	choices, _ := e.itemChoices()
	i := slices.IndexFunc(choices.Items, func(c rules.ItemChoice) bool { return c.Item == item })
	if i < 0 || !choices.Items[i].Used {
		return
	}
	c := choices.Items[i]
	if slices.ContainsFunc(e.accounts(), func(a rules.PaymentAccount) bool { return a.ID == c.PaymentAccountID }) {
		e.ChooseAccount(c.PaymentAccountID)
		if c.PaymentMethod != "" {
			e.ChooseMethod(c.PaymentMethod)
		}
	}
	if c.Currency == e.Amount.Currency && e.Amount.blank() {
		e.Amount = showing(c.Currency, c.Amount)
		e.Amount.dim = true
		e.filledIn = c.Currency
	}
	e.fillSecond()
}

func (e *Entry) TypeItem(text string) {
	if text == e.Item {
		return
	}
	e.Item = text
	e.dropLastAmount()
}

func (e *Entry) dropLastAmount() {
	if e.filledIn != "" && e.Amount.dim {
		e.Amount = Calculator{Currency: e.Amount.Currency}
	}
	e.filledIn = ""
}

func (e *Entry) dropLastAmountOfAnotherCurrency() {
	if e.filledIn != "" && e.filledIn != e.Amount.Currency {
		e.dropLastAmount()
	}
}

func (e *Entry) forgetItems() {
	e.dropLastAmount()
	e.Items, e.ItemsReady, e.itemsFor = rules.ItemUsage{}, false, ""
}

func (e *Entry) useGlobalLast() {
	choices, ok := e.itemChoices()
	if !ok || choices.Default.PaymentAccountID == "" {
		return
	}
	sub, _ := e.subcategory()
	if e.global == nil {
		e.global = map[rules.Kind]LastUse{}
	}
	e.global[sub.Kind] = LastUse{PaymentAccountID: choices.Default.PaymentAccountID, PaymentMethod: choices.Default.PaymentMethod}
	if !e.paymentChosen && !e.Editing() {
		e.fitAccount()
	}
}

func (a *App) SetItemUsage(subcategoryID string, u rules.ItemUsage) {
	e := a.Entry
	if e == nil || e.SubcategoryID != subcategoryID {
		return
	}
	e.Items, e.ItemsReady, e.itemsFor = u, true, subcategoryID
	e.useGlobalLast()
}
