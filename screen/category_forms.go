package screen

import (
	"slices"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

type CategoryForm struct {
	Kind   rules.Kind
	Name   string
	Change FormChange

	category rules.Category
}

func (f *CategoryForm) Editing() bool { return f.category.ID != "" }

type SubcategoryForm struct {
	Kind       rules.Kind
	CategoryID string
	Name       string
	Icon       string
	Swatch     int
	Archived   bool
	System     bool
	Note       string
	Change     FormChange

	subcategory   rules.Subcategory
	categories    []rules.Category
	subcategories []rules.Subcategory
	forEntry      bool
}

func (f *SubcategoryForm) Editing() bool { return f.subcategory.ID != "" }

func (f *SubcategoryForm) Categories() []Choice {
	var out []Choice
	for _, c := range f.categories {
		if c.Kind == f.Kind && !c.Archived {
			out = append(out, Choice{c.ID, c.Name})
		}
	}
	return out
}

func (f *SubcategoryForm) Taken() string {
	name := strings.TrimSpace(f.Name)
	if name == "" {
		return ""
	}
	for _, s := range f.subcategories {
		if s.ID != f.subcategory.ID && s.CategoryID == f.CategoryID && s.Name == name {
			c, _ := categoryOf(f.categories, f.CategoryID)
			return "「" + c.Name + "」裡已有「" + name + "」"
		}
	}
	return ""
}

func (f *SubcategoryForm) ChooseCategory(id string) {
	to, ok := categoryOf(f.categories, id)
	if !ok || to.Kind != f.Kind || to.Archived {
		return
	}
	from, _ := categoryOf(f.categories, f.CategoryID)
	f.CategoryID = id
	if f.Editing() {
		return
	}
	if f.Icon == from.Icon {
		f.Icon = to.Icon
	}
	if f.Swatch == CategorySwatch(f.categories, from.ID) {
		f.Swatch = CategorySwatch(f.categories, to.ID)
	}
}

type NameForm struct {
	Name   string
	Change FormChange

	id       string
	forEntry bool
}

func (f *NameForm) Editing() bool { return f.id != "" }

func categoryOf(categories []rules.Category, id string) (rules.Category, bool) {
	i := slices.IndexFunc(categories, func(c rules.Category) bool { return c.ID == id })
	if i < 0 {
		return rules.Category{}, false
	}
	return categories[i], true
}

func (a *App) settings() rules.Settings { return a.settingsBase }

func (a *App) OpenCategoryForm(id string, kind rules.Kind) {
	f := &CategoryForm{Kind: kind}
	if id != "" {
		c, ok := categoryOf(a.settings().Categories, id)
		if !ok {
			return
		}
		f = &CategoryForm{Kind: c.Kind, Name: c.Name, category: c}
	}
	a.CategoryForm = f
}

func (a *App) CategorySave() (Submission, bool) {
	f := a.CategoryForm
	if f == nil {
		return Submission{}, false
	}
	c := f.category
	c.Name = f.Name
	if !f.Editing() {
		c = rules.Category{ID: NewID(), Kind: f.Kind, Name: f.Name, Icon: "ellipsis", SortOrder: a.lastCategoryOrder(f.Kind) + 1}
	}
	return a.sendSettingsChange(&f.Change, rules.SaveCategory{Category: c}, false)
}

func (a *App) CategoryArchive(archived bool) (Submission, bool) {
	f := a.CategoryForm
	if f == nil || !f.Editing() {
		return Submission{}, false
	}
	return a.archiveCategory(&f.Change, f.category, archived)
}

func (a *App) CategorySetArchived(id string, archived bool) (Submission, bool) {
	c, ok := categoryOf(a.settings().Categories, id)
	if !ok {
		return Submission{}, false
	}
	return a.archiveCategory(&a.CategoriesChange, c, archived)
}

func (a *App) archiveCategory(change *FormChange, c rules.Category, archived bool) (Submission, bool) {
	c.Archived = archived
	return a.sendSettingsChange(change, rules.SaveCategory{Category: c}, false)
}

func (a *App) lastCategoryOrder(kind rules.Kind) int {
	last := 0
	for _, c := range a.settings().Categories {
		if c.Kind == kind {
			last = max(last, c.SortOrder)
		}
	}
	return last
}

func (a *App) OpenSubcategoryForm(id, categoryID string) {
	a.SubcategoryForm = a.subcategoryForm(id, categoryID)
}

func (a *App) EntryAddSubcategory() {
	if a.Entry == nil {
		return
	}
	categoryID := a.Entry.CategoryID
	if categoryID == "" {
		categoryID = a.firstCategory(a.Entry.Kind)
	}
	if f := a.subcategoryForm("", categoryID); f != nil && f.Kind == a.Entry.Kind {
		f.forEntry = true
		a.SubcategoryForm = f
	}
}

func (a *App) firstCategory(kind rules.Kind) string {
	first := rules.Category{}
	for _, c := range a.settings().Categories {
		if c.Kind == kind && !c.Archived && (first.ID == "" || c.SortOrder < first.SortOrder) {
			first = c
		}
	}
	return first.ID
}

func (a *App) subcategoryForm(id, categoryID string) *SubcategoryForm {
	s := a.settings()
	if id != "" {
		i := slices.IndexFunc(s.Subcategories, func(x rules.Subcategory) bool { return x.ID == id })
		if i < 0 {
			return nil
		}
		sub := s.Subcategories[i]
		return &SubcategoryForm{
			Kind: sub.Kind, CategoryID: sub.CategoryID, Name: sub.Name, Icon: sub.Icon, Swatch: sub.Swatch,
			Archived: sub.Archived, System: sub.IsSystem, Note: systemNotes[sub.ID], subcategory: sub, categories: s.Categories,
			subcategories: s.Subcategories,
		}
	}
	c, ok := categoryOf(s.Categories, categoryID)
	if !ok || c.Archived {
		return nil
	}
	return &SubcategoryForm{Kind: c.Kind, CategoryID: c.ID, Icon: c.Icon, Swatch: CategorySwatch(s.Categories, c.ID), categories: s.Categories, subcategories: s.Subcategories}
}

func (a *App) SubcategorySave() (Submission, bool) {
	f := a.SubcategoryForm
	if f == nil {
		return Submission{}, false
	}
	sub := f.subcategory
	sub.Name, sub.Icon, sub.Swatch = f.Name, f.Icon, f.Swatch
	if !f.Editing() {
		sub.ID, sub.Kind = NewID(), f.Kind
	}
	if !f.Editing() || sub.CategoryID != f.CategoryID {
		sub.CategoryID, sub.SortOrder = f.CategoryID, a.lastSubcategoryOrder(f.CategoryID)+1
	}
	return a.sendSettingsChange(&f.Change, rules.SaveSubcategory{Subcategory: sub}, f.forEntry)
}

func (a *App) SubcategoryArchive(archived bool) (Submission, bool) {
	f := a.SubcategoryForm
	if f == nil || !f.Editing() {
		return Submission{}, false
	}
	return a.setArchived(&f.Change, f.subcategory, archived)
}

func (a *App) setArchived(change *FormChange, sub rules.Subcategory, archived bool) (Submission, bool) {
	sub.Archived = archived
	return a.sendSettingsChange(change, rules.SaveSubcategory{Subcategory: sub}, false)
}

func (a *App) SubcategorySetArchived(id string, archived bool) (Submission, bool) {
	subs := a.settings().Subcategories
	i := slices.IndexFunc(subs, func(s rules.Subcategory) bool { return s.ID == id })
	if i < 0 {
		return Submission{}, false
	}
	return a.setArchived(&a.CategoriesChange, subs[i], archived)
}

func (a *App) lastSubcategoryOrder(categoryID string) int {
	last := 0
	for _, s := range a.settings().Subcategories {
		if s.CategoryID == categoryID && !s.IsSystem {
			last = max(last, s.SortOrder)
		}
	}
	return last
}

func (a *App) OpenTagForm(id string) {
	a.TagForm = nil
	if id == "" {
		a.TagForm = &NameForm{}
		return
	}
	tags := a.settings().Tags
	if i := slices.IndexFunc(tags, func(t rules.Tag) bool { return t.ID == id }); i >= 0 {
		a.TagForm = &NameForm{Name: tags[i].Name, id: id}
	}
}

func (a *App) EntryAddTag() {
	if a.Entry != nil {
		a.TagForm = &NameForm{forEntry: true}
	}
}

func (a *App) TagSave() (Submission, bool) {
	f := a.TagForm
	if f == nil {
		return Submission{}, false
	}
	t := rules.Tag{ID: f.id, Name: f.Name}
	if !f.Editing() {
		t.ID = NewID()
	}
	return a.sendSettingsChange(&f.Change, rules.SaveTag{Tag: t}, f.forEntry)
}

func (a *App) OpenMerchantForm(id string) {
	a.MerchantForm = nil
	if id == "" {
		a.MerchantForm = &NameForm{}
		return
	}
	merchants := a.settings().Merchants
	if i := slices.IndexFunc(merchants, func(m rules.Merchant) bool { return m.ID == id }); i >= 0 {
		a.MerchantForm = &NameForm{Name: merchants[i].Name, id: id}
	}
}

func (a *App) MerchantSave() (Submission, bool) {
	f := a.MerchantForm
	if f == nil {
		return Submission{}, false
	}
	m := rules.Merchant{ID: f.id, Name: f.Name}
	if !f.Editing() {
		m.ID = NewID()
	}
	return a.sendSettingsChange(&f.Change, rules.SaveMerchant{Merchant: m}, f.forEntry)
}

func (a *App) CloseCategoryForms() {
	a.CategoryForm, a.SubcategoryForm, a.TagForm, a.MerchantForm = nil, nil, nil, nil
}

func (a *App) closeCategoryForm(change *FormChange) {
	switch {
	case a.CategoryForm != nil && &a.CategoryForm.Change == change:
		a.CategoryForm = nil
	case a.SubcategoryForm != nil && &a.SubcategoryForm.Change == change:
		a.SubcategoryForm = nil
	case a.TagForm != nil && &a.TagForm.Change == change:
		a.TagForm = nil
	case a.MerchantForm != nil && &a.MerchantForm.Change == change:
		a.MerchantForm = nil
	}
}

func (a *App) sendSettingsChange(change *FormChange, c rules.Change, forEntry bool) (Submission, bool) {
	if a.changeSending == nil {
		if _, err := applied(a.settings(), c); err != nil {
			return a.changeFailed(change, errorText(err))
		}
	}
	sub, ok := a.sendChanges(change, c)
	if ok {
		a.changeSending.settings, a.changeSending.forEntry = c, forEntry
	}
	return sub, ok
}

func applied(s rules.Settings, c rules.Change) (rules.Settings, error) {
	l := rules.NewLedger(0, s)
	commit, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{c}, Now: time.Unix(0, 0)})
	if err != nil {
		return s, err
	}
	return l.Apply(commit, 1).Settings(), nil
}

func (a *App) settingsChanged(c rules.Change, forEntry bool) {
	if a.settingsReady {
		s, _ := applied(a.settingsBase, c)
		a.SetSettings(s, a.subcategoryUses, a.merchantTagUses)
	}
	if e := a.Entry; forEntry && e != nil {
		switch c := c.(type) {
		case rules.SaveSubcategory:
			if sub := c.Subcategory; sub.Kind == e.Kind {
				e.ChooseSubcategory(sub.ID)
			}
		case rules.SaveTag:
			if !slices.Contains(e.TagIDs, c.Tag.ID) {
				e.ToggleTag(c.Tag.ID)
			}
		case rules.SaveMerchant:
			if e.Kind != rules.KindTransfer {
				e.ChooseMerchant(c.Merchant.ID)
			}
		}
	}
}
