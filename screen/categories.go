package screen

import (
	"cmp"
	"slices"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

func newCategoriesState() CategoriesState {
	return CategoriesState{
		CategoriesOpen:   ui.NewSignal(false),
		CategoriesKind:   ui.NewSignal(rules.Kind("")),
		Categories:       ui.NewSignalFunc(Categories{}, nil),
		CategoryForm:     ui.NewSignal[*CategoryForm](nil),
		SubcategoryForm:  ui.NewSignal[*SubcategoryForm](nil),
		TagForm:          ui.NewSignal[*NameForm](nil),
		MerchantForm:     ui.NewSignal[*NameForm](nil),
		CategoriesChange: ui.NewSignal(FormChange{}),
	}
}

type Categories struct {
	Ready           bool
	Expense, Income CategoryList
	Tags, Merchants []Choice

	uses rules.MerchantTagUses
}

func (c Categories) TagUses(id string) int { return c.uses.Tags.Counts[id] }

func (c Categories) MerchantUses(id string) int { return c.uses.Merchants.Counts[id] }

type CategoryList struct {
	Categories            []CategoryRow
	ArchivedCategories    []CategoryRow
	ArchivedSubcategories []SubcategoryRow
}

type CategoryRow struct {
	ID, Name, Icon string
	Swatch         int
	CanArchive     bool
	Subcategories  []SubcategoryRow
}

type SubcategoryRow struct {
	ID, CategoryID     string
	Name, Icon         string
	Swatch             int
	System, CanArchive bool
	Archived           bool
	Note, CategoryName string
}

var systemNotes = map[string]string{
	rules.FxGainLossID:        "系統子類別・外幣的匯兌損益記在這裡",
	rules.UnrecordedExpenseID: "系統子類別・盤點的差額記在這裡",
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
		Ready:   true,
		Expense: categoryList(s, rules.KindExpense), Income: categoryList(s, rules.KindIncome),
		Tags: tagChoices(s.Tags, u.Tags), Merchants: merchantChoices(s.Merchants, u.Merchants),
		uses: u,
	}
}

func categoryList(s rules.Settings, kind rules.Kind) CategoryList {
	var out CategoryList
	for _, c := range s.Categories {
		if c.Kind != kind {
			continue
		}
		g := CategoryRow{ID: c.ID, Name: c.Name, Icon: c.Icon, Swatch: CategorySwatch(s.Categories, c.ID), CanArchive: true}
		for _, sub := range s.Subcategories {
			if sub.CategoryID != c.ID {
				continue
			}
			g.CanArchive = g.CanArchive && !sub.IsSystem
			row := SubcategoryRow{
				ID: sub.ID, CategoryID: c.ID, Name: sub.Name, Icon: sub.Icon, Swatch: sub.Swatch,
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

func (a *App) CanChangeCategories() bool { return true }

func (a *App) OpenCategories() {
	kind := rules.KindExpense
	if e := a.EntryState.Entry.Peek(); e != nil && e.Kind.Peek() == rules.KindIncome {
		kind = rules.KindIncome
	}
	a.CategoriesState.CategoriesKind.Set(kind)
	a.CategoriesState.CategoriesOpen.Set(true)
	if a.settingsReady.Peek() && !a.CategoriesState.Categories.Peek().Ready {
		a.refreshOpenCategories()
	}
}

func (a *App) CloseCategories() {
	a.CategoriesState.CategoriesOpen.Set(false)
	a.CloseCategoryForms()
}

var categorySwatches = []int{1, 4, 2, 6, 3, 10, 7, 9, 5, 8}

func CategorySwatch(categories []rules.Category, id string) int {
	c, ok := categoryOf(categories, id)
	if !ok {
		return categorySwatches[0]
	}
	same := slices.DeleteFunc(slices.Clone(categories), func(x rules.Category) bool { return x.Kind != c.Kind })
	slices.SortStableFunc(same, func(a, b rules.Category) int {
		return cmp.Or(cmp.Compare(a.SortOrder, b.SortOrder), cmp.Compare(a.ID, b.ID))
	})
	i := slices.IndexFunc(same, func(x rules.Category) bool { return x.ID == id })
	return categorySwatches[i%len(categorySwatches)]
}
