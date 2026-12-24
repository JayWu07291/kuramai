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
	subID := e.SubcategoryID.Get()
	if subID == "" || e.Kind.Get() == rules.KindTransfer {
		return "", false
	}
	return subID, e.itemsFor.Get() != subID
}

func (e *Entry) subcategory() (rules.Subcategory, bool) {
	subs := e.settings.Get().Subcategories
	subID := e.SubcategoryID.Get()
	i := slices.IndexFunc(subs, func(s rules.Subcategory) bool { return s.ID == subID })
	if i < 0 {
		return rules.Subcategory{}, false
	}
	return subs[i], true
}

func (e *Entry) itemChoices() (rules.ItemChoices, bool) {
	sub, ok := e.subcategory()
	if !ok || e.itemsFor.Get() != sub.ID || !e.ItemsReady.Get() {
		return rules.ItemChoices{}, false
	}
	return rules.ItemChoicesOf(e.Items.Get(), sub, e.settings.Get().PaymentAccounts), true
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
	if e.isSending() {
		return
	}
	e.Item.Set(item)
	e.prefilledItem = ""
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
	if c.Currency == e.Amount.Currency.Peek() && e.Amount.blankPeek() {
		e.Amount.setShowing(c.Currency, c.Amount, true)
		e.filledIn = c.Currency
	}
	e.fillSecond()
}

func (e *Entry) TypeItem(text string) {
	if e.isSending() || text == e.Item.Peek() {
		return
	}
	e.Item.Set(text)
	e.dropLastAmount()
}

func (e *Entry) DropLastAmount() {
	if e.isSending() {
		return
	}
	e.dropLastAmount()
}

func (e *Entry) dropLastAmount() {
	if e.filledIn != "" && e.Amount.dim.Peek() {
		e.Amount.clearTo(e.Amount.Currency.Peek())
	}
	e.filledIn = ""
}

func (e *Entry) dropLastAmountOfAnotherCurrency() {
	if e.filledIn != "" && e.filledIn != e.Amount.Currency.Peek() {
		e.dropLastAmount()
	}
}

func (e *Entry) forgetItems() {
	e.dropLastAmount()
	e.Items.Set(rules.ItemUsage{})
	e.ItemsReady.Set(false)
	e.itemsFor.Set("")
}

func (e *Entry) useGlobalLast() {
	if e.isSending() {
		return
	}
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
	e := a.EntryState.Entry.Peek()
	if e == nil || e.SubcategoryID.Peek() != subcategoryID {
		return
	}
	e.Items.Set(u)
	e.ItemsReady.Set(true)
	e.itemsFor.Set(subcategoryID)
	e.useGlobalLast()
}
