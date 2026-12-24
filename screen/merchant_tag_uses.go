package screen

import (
	"slices"
	"strings"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

func merchantChoices(merchants []rules.Merchant, u rules.Uses) []Choice {
	var out []Choice
	for _, m := range rules.MerchantsByUse(merchants, u) {
		out = append(out, Choice{m.ID, m.Name})
	}
	return out
}

func tagChoices(tags []rules.Tag, u rules.Uses) []Choice {
	var out []Choice
	for _, t := range rules.TagsByUse(tags, u) {
		out = append(out, Choice{t.ID, t.Name})
	}
	return out
}

func usedOnly(choices []Choice, u rules.Uses) []Choice {
	return slices.DeleteFunc(choices, func(c Choice) bool { return u.Counts[c.ID] == 0 })
}

func choiceNamed(choices []Choice, name string) (Choice, bool) {
	i := slices.IndexFunc(choices, func(c Choice) bool { return c.Name == name })
	if i < 0 {
		return Choice{}, false
	}
	return choices[i], true
}

func (a *App) EntryNewMerchant(name string) (Submission, bool) {
	e := a.EntryState.Entry.Peek()
	name = strings.TrimSpace(name)
	if e == nil || name == "" || e.Kind.Peek() == rules.KindTransfer {
		return Submission{}, false
	}
	if m, ok := choiceNamed(e.Merchants(), name); ok {
		e.ChooseMerchant(m.ID)
		return Submission{}, false
	}
	a.CategoriesState.MerchantForm.Set(&NameForm{Name: ui.NewSignal(name), Change: ui.NewSignal(FormChange{}), forEntry: true})
	return a.MerchantSave()
}

func (a *App) EntryNewTag(name string) (Submission, bool) {
	e := a.EntryState.Entry.Peek()
	name = strings.TrimSpace(name)
	if e == nil || name == "" {
		return Submission{}, false
	}
	if t, ok := choiceNamed(e.Tags(), name); ok {
		if !slices.Contains(e.TagIDs.Peek(), t.ID) {
			e.ToggleTag(t.ID)
		}
		return Submission{}, false
	}
	a.CategoriesState.TagForm.Set(&NameForm{Name: ui.NewSignal(name), Change: ui.NewSignal(FormChange{}), forEntry: true})
	return a.TagSave()
}
