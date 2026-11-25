package screen

import (
	"slices"
	"strings"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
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

func (a *App) MerchantTagUsesCached(u rules.MerchantTagUses, ok bool) {
	if e := a.Entry; e != nil && !e.merchantTagShown {
		e.merchantTagShown = true
		if ok {
			e.merchantTagUses = u
		}
	}
	if ok {
		a.useMerchantTagUses(u)
	}
}

func (a *App) MerchantTagUsesRead(u rules.MerchantTagUses, err error) {
	a.reloginOrUpdate(err)
	if a.Phase == PhaseReady && err == nil {
		a.useMerchantTagUses(u)
	}
}

func (a *App) useMerchantTagUses(u rules.MerchantTagUses) {
	a.merchantTagUses = u
	if a.Categories.Loaded {
		a.Categories.Content = BuildCategories(a.settingsBase, u)
	}
}

func choiceNamed(choices []Choice, name string) (Choice, bool) {
	i := slices.IndexFunc(choices, func(c Choice) bool { return c.Name == name })
	if i < 0 {
		return Choice{}, false
	}
	return choices[i], true
}

func (a *App) EntryNewMerchant(name string) (syncer.Submission, bool) {
	e := a.Entry
	name = strings.TrimSpace(name)
	if e == nil || name == "" || e.Kind == rules.KindTransfer {
		return syncer.Submission{}, false
	}
	if m, ok := choiceNamed(e.Merchants(), name); ok {
		e.ChooseMerchant(m.ID)
		return syncer.Submission{}, false
	}
	a.MerchantForm = &NameForm{Name: name, forEntry: true}
	return a.MerchantSave()
}

func (a *App) EntryNewTag(name string) (syncer.Submission, bool) {
	e := a.Entry
	name = strings.TrimSpace(name)
	if e == nil || name == "" {
		return syncer.Submission{}, false
	}
	if t, ok := choiceNamed(e.Tags(), name); ok {
		if !slices.Contains(e.TagIDs, t.ID) {
			e.ToggleTag(t.ID)
		}
		return syncer.Submission{}, false
	}
	a.TagForm = &NameForm{Name: name, forEntry: true}
	return a.TagSave()
}
