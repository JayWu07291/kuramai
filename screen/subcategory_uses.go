package screen

import "github.com/JayWu07291/kuramai/rules"

func (a *App) EntrySubcategoryUsesCached(u rules.Uses, ok bool) {
	e := a.Entry
	if e == nil || e.usesShown {
		return
	}
	e.usesShown = true
	if ok {
		e.subcategoryUses = u
		e.fitCategory()
	}
}

func (a *App) EntrySubcategoryUsesRead(_ rules.Uses, err error) {
	a.reloginOrUpdate(err)
}
