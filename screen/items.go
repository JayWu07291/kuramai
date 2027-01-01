package screen

import (
	"slices"
	"strings"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

type ItemRow struct {
	Item   string
	Label  string
	Detail string
}

type ItemsKey struct {
	SubcategoryID string
	Stamp         view.ReadStamp
}

func (e *Entry) ItemsWanted() (ItemsKey, bool) {
	subID := e.SubcategoryID.Get()
	if subID == "" || e.Kind.Get() == rules.KindTransfer {
		return ItemsKey{}, false
	}
	key := ItemsKey{SubcategoryID: subID, Stamp: e.ledger.Get()}
	return key, e.itemsFor.Get() != key
}

func (e *Entry) subcategory() (rules.Subcategory, bool) {
	id := e.SubcategoryID.Get()
	subs := selectableSubcategories(e.Kind.Get(), e.settings.Get(), e.subcategoryUses.Get(), e.original)
	i := slices.IndexFunc(subs, func(s rules.Subcategory) bool { return s.ID == id })
	if i < 0 {
		return rules.Subcategory{}, false
	}
	return subs[i], true
}

func (e *Entry) itemChoices() (rules.ItemChoices, bool) {
	sub, ok := e.subcategory()
	if read := e.itemsFor.Get(); !ok || read.SubcategoryID != sub.ID || !sameLedger(read.Stamp, e.ledger.Get()) || !e.ItemsReady.Get() {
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
	choices, ready := e.itemChoices()
	e.apply(func(m *entryFSM, f entryFacts) { m.chooseItem(item, choices, ready, f) })
}

func (e *Entry) TypeItem(text string) {
	e.apply(func(m *entryFSM, _ entryFacts) {
		if text != e.Item.Peek() {
			m.typeItem(text)
		}
	})
}

func (e *Entry) SyncTypedItem() {
	e.apply(func(m *entryFSM, _ entryFacts) { m.typeItem(e.Item.Peek()) })
}

func (e *Entry) clearItems() {
	e.Items.Set(rules.ItemUsage{})
	e.ItemsReady.Set(false)
	e.itemsFor.Set(ItemsKey{})
}

func (e *Entry) recallItems(m *entryFSM) {
	if choices, ok := e.itemChoices(); ok {
		sub, _ := e.subcategory()
		m.readItems(sub, choices)
	}
}

func (a *App) SetItemUsage(key ItemsKey, u rules.ItemUsage) {
	e := a.EntryState.Entry.Peek()
	if e == nil || e.SubcategoryID.Peek() != key.SubcategoryID || e.ledger.Peek() != key.Stamp || a.ledger.retired.has(key.Stamp.StoreID) {
		return
	}
	e.Items.Set(u)
	e.ItemsReady.Set(true)
	e.itemsFor.Set(key)
	e.apply(func(m *entryFSM, _ entryFacts) { e.recallItems(m) })
}
