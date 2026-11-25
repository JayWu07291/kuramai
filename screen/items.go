package screen

import (
	"slices"

	"github.com/JayWu07291/kuramai/rules"
)

type ItemRow struct {
	Item  string
	Label string
}

func (e *Entry) ItemsWanted() (subcategoryID string, ok bool) {
	if e.SubcategoryID == "" || e.Kind == rules.KindTransfer {
		return "", false
	}
	return e.SubcategoryID, e.itemsFor != e.SubcategoryID || e.Items.NeedsRead()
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
	if !ok || e.itemsFor != sub.ID || !e.Items.Loaded {
		return rules.ItemChoices{}, false
	}
	return rules.ItemChoicesOf(e.Items.Content, sub, e.settings.PaymentAccounts), true
}

func (e *Entry) FrequentItems() []ItemRow {
	sub, ok := e.subcategory()
	if !ok {
		return nil
	}
	out := []ItemRow{{Label: sub.Name}}
	choices, _ := e.itemChoices()
	return append(out, itemRowsOf(choices.Items)...)
}

func (e *Entry) MoreItems() []ItemRow {
	choices, _ := e.itemChoices()
	return itemRowsOf(choices.Items)
}

func itemRowsOf(choices []rules.ItemChoice) []ItemRow {
	var out []ItemRow
	for _, c := range choices {
		out = append(out, ItemRow{Item: c.Item, Label: c.Item})
	}
	return out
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
	e.Items, e.itemsFor = Page[rules.ItemUsage]{}, ""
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

func (a *App) entryItems(subcategoryID string) bool {
	e := a.Entry
	if e == nil || e.SubcategoryID != subcategoryID {
		return false
	}
	if e.itemsFor != subcategoryID {
		e.Items, e.itemsFor = Page[rules.ItemUsage]{}, subcategoryID
	}
	return true
}

func (a *App) EntryItemsCached(subcategoryID string, u rules.ItemUsage, ok bool) {
	if !a.entryItems(subcategoryID) {
		return
	}
	a.Entry.Items.show(u, ok)
	a.Entry.useGlobalLast()
}

func (a *App) EntryItemsLoading() {
	if a.Entry != nil {
		a.Entry.Items.load()
	}
}

func (a *App) EntryItemsRead(subcategoryID string, u rules.ItemUsage, err error) {
	a.reloginOrUpdate(err)
	if a.Phase != PhaseReady || !a.entryItems(subcategoryID) {
		return
	}
	a.Entry.Items.asked = true
	a.Entry.Items.finish(u, err)
	a.Entry.useGlobalLast()
}
