package screen

import (
	"slices"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

type ItemRow struct {
	Item   string
	Label  string
	Hidden bool
}

type filledAmount struct {
	expr     string
	currency string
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
	return rules.ItemChoicesOf(e.Items.Content, e.today, sub, e.settings.PaymentAccounts), true
}

func (e *Entry) FrequentItems() []ItemRow {
	sub, ok := e.subcategory()
	if !ok {
		return nil
	}
	out := []ItemRow{{Label: sub.Name}}
	choices, _ := e.itemChoices()
	for _, c := range choices.Frequent {
		out = append(out, ItemRow{Item: c.Item, Label: c.Item})
	}
	return out
}

func (e *Entry) MoreItems() []ItemRow {
	choices, _ := e.itemChoices()
	var out []ItemRow
	for _, c := range choices.More {
		out = append(out, ItemRow{Item: c.Item, Label: c.Item, Hidden: c.Hidden})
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
	i := slices.IndexFunc(choices.More, func(c rules.ItemChoice) bool { return c.Item == item })
	if i < 0 || !choices.More[i].Used {
		return
	}
	c := choices.More[i]
	if slices.ContainsFunc(e.accounts(), func(a rules.PaymentAccount) bool { return a.ID == c.PaymentAccountID }) {
		e.ChooseAccount(c.PaymentAccountID)
		if c.PaymentMethod != "" {
			e.ChooseMethod(c.PaymentMethod)
		}
	}
	if c.Currency == e.Amount.Currency && e.Amount.Expr == "" {
		e.Amount.Expr = amountExpr(c.Amount, c.Currency)
		e.filled = &filledAmount{expr: e.Amount.Expr, currency: c.Currency}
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
	if e.filled != nil && e.Amount.Expr == e.filled.expr {
		e.Amount.Expr = ""
	}
	e.filled = nil
}

func (e *Entry) dropLastAmountOfAnotherCurrency() {
	if e.filled != nil && e.filled.currency != e.Amount.Currency {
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

func (a *App) SetItemHidden(item string, hidden bool) (syncer.Submission, bool) {
	e := a.Entry
	if e == nil || e.itemsFor == "" {
		return syncer.Submission{}, false
	}
	if !a.online {
		e.Items.Error = "隱藏品項需要連線"
		return syncer.Submission{}, false
	}
	e.Items.Error = ""
	change := rules.SaveItemPreference{SubcategoryID: e.itemsFor, Item: item, Hidden: hidden}
	sub := syncer.Submission{ID: syncer.NewID(), Changes: []rules.Change{change}}
	if a.itemPreferences == nil {
		a.itemPreferences = map[string]rules.SaveItemPreference{}
	}
	a.itemPreferences[sub.ID] = change
	return sub, true
}

func (a *App) ItemHiddenSent(id string, err error) {
	change, ok := a.itemPreferences[id]
	delete(a.itemPreferences, id)
	a.reloginOrUpdate(err)
	e := a.Entry
	if !ok || e == nil || e.itemsFor != change.SubcategoryID {
		return
	}
	if err != nil {
		e.Items.Error = errorText(err)
		return
	}
	items := e.Items.Content.Items
	if i := slices.IndexFunc(items, func(x rules.ItemUse) bool { return x.Item == change.Item }); i >= 0 {
		items = slices.Clone(items)
		items[i].Hidden = change.Hidden
	} else {
		items = append(slices.Clone(items), rules.ItemUse{Item: change.Item, Hidden: change.Hidden})
	}
	e.Items.Content.Items = items
}
