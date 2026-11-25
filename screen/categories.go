package screen

import (
	"cmp"
	"slices"

	"github.com/JayWu07291/kuramai/rules"
)

type Categories struct {
	Expense, Income CategoryList
	Tags, Merchants []Choice
}

type CategoryList struct {
	Categories            []CategoryRow
	ArchivedCategories    []CategoryRow
	ArchivedSubcategories []SubcategoryRow
}

type CategoryRow struct {
	ID, Name, Icon, Color string
	CanArchive            bool
	Subcategories         []SubcategoryRow
}

type SubcategoryRow struct {
	ID, CategoryID     string
	Name, Icon, Color  string
	System, CanArchive bool
	Archived           bool
	Note, CategoryName string
}

var systemNotes = map[string]string{
	rules.FxGainLossID:     "系統子類別・外幣的匯兌損益記在這裡",
	rules.UnrecordedCashID: "系統子類別・現金盤點的差額記在這裡",
}

func ordered(s rules.Settings) rules.Settings {
	s.Categories = slices.Clone(s.Categories)
	slices.SortStableFunc(s.Categories, func(a, b rules.Category) int { return cmp.Compare(a.SortOrder, b.SortOrder) })
	s.Subcategories = slices.Clone(s.Subcategories)
	slices.SortStableFunc(s.Subcategories, func(a, b rules.Subcategory) int {
		return cmp.Or(compareBool(a.IsSystem, b.IsSystem), cmp.Compare(a.SortOrder, b.SortOrder))
	})
	return s
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

func BuildCategories(s rules.Settings, u rules.MerchantTagUses) Categories {
	s = ordered(s)
	return Categories{
		Expense: categoryList(s, rules.KindExpense), Income: categoryList(s, rules.KindIncome),
		Tags: tagChoices(s.Tags, u.Tags), Merchants: merchantChoices(s.Merchants, u.Merchants),
	}
}

func categoryList(s rules.Settings, kind rules.Kind) CategoryList {
	var out CategoryList
	for _, c := range s.Categories {
		if c.Kind != kind {
			continue
		}
		g := CategoryRow{ID: c.ID, Name: c.Name, Icon: c.Icon, Color: c.Color, CanArchive: true}
		for _, sub := range s.Subcategories {
			if sub.CategoryID != c.ID {
				continue
			}
			g.CanArchive = g.CanArchive && !sub.IsSystem
			row := SubcategoryRow{
				ID: sub.ID, CategoryID: c.ID, Name: sub.Name, Icon: sub.Icon, Color: sub.Color,
				System: sub.IsSystem, CanArchive: !sub.IsSystem, Archived: sub.Archived, Note: systemNotes[sub.ID], CategoryName: c.Name,
			}
			if sub.Archived && !c.Archived {
				out.ArchivedSubcategories = append(out.ArchivedSubcategories, row)
				continue
			}
			g.Subcategories = append(g.Subcategories, row)
		}
		if c.Archived {
			out.ArchivedCategories = append(out.ArchivedCategories, g)
		} else {
			out.Categories = append(out.Categories, g)
		}
	}
	return out
}

func (a *App) CanChangeCategories() bool { return a.online }

func (a *App) OpenCategories() {
	a.CategoriesOpen, a.CategoriesKind = true, rules.KindExpense
	if a.Entry != nil && a.Entry.Kind == rules.KindIncome {
		a.CategoriesKind = rules.KindIncome
	}
	a.Categories.reopen()
}

func (a *App) CloseCategories() {
	a.CategoriesOpen = false
	a.CloseCategoryForms()
}

func (a *App) CategoriesCached(s rules.Settings, ok bool) {
	if ok {
		a.settingsRead(s)
	}
	a.Categories.show(BuildCategories(a.settingsBase, a.merchantTagUses), ok)
}

func (a *App) CategoriesLoading() { a.Categories.load() }

func (a *App) CategoriesRead(s rules.Settings, err error) {
	a.reloginOrUpdate(err)
	if a.Phase != PhaseReady {
		return
	}
	if err == nil {
		a.settingsRead(s)
	}
	a.Categories.finish(BuildCategories(a.settingsBase, a.merchantTagUses), err)
}

func (a *App) settingsRead(s rules.Settings) {
	a.settingsBase = s
	if a.Categories.Loaded {
		a.Categories.Content = BuildCategories(s, a.merchantTagUses)
	}
}
