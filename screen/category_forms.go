package screen

import (
	"slices"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

type CategoryForm struct {
	Kind   rules.Kind
	Name   *ui.Signal[string]
	Change *ui.Signal[FormChange]

	category rules.Category
}

func (f *CategoryForm) Editing() bool { return f.category.ID != "" }

type SubcategoryForm struct {
	Kind       rules.Kind
	CategoryID *ui.Signal[string]
	Name       *ui.Signal[string]
	Icon       *ui.Signal[string]
	Swatch     *ui.Signal[int]
	Archived   bool
	System     bool
	Note       string
	Change     *ui.Signal[FormChange]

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
	name := strings.TrimSpace(f.Name.Get())
	if name == "" {
		return ""
	}
	catID := f.CategoryID.Get()
	for _, s := range f.subcategories {
		if s.ID != f.subcategory.ID && s.CategoryID == catID && s.Name == name {
			c, _ := categoryOf(f.categories, catID)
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
	from, _ := categoryOf(f.categories, f.CategoryID.Peek())
	f.CategoryID.Set(id)
	if f.Editing() {
		return
	}
	if f.Icon.Peek() == from.Icon {
		f.Icon.Set(to.Icon)
	}
	if f.Swatch.Peek() == CategorySwatch(f.categories, from.ID) {
		f.Swatch.Set(CategorySwatch(f.categories, to.ID))
	}
}

type NameForm struct {
	Name   *ui.Signal[string]
	Change *ui.Signal[FormChange]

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

func (a *App) settings() rules.Settings { return a.settingsBase.Peek() }

func (a *App) OpenCategoryForm(id string, kind rules.Kind) {
	f := &CategoryForm{Kind: kind, Name: ui.NewSignal(""), Change: ui.NewSignal(FormChange{})}
	if id != "" {
		c, ok := categoryOf(a.settings().Categories, id)
		if !ok {
			return
		}
		f = &CategoryForm{Kind: c.Kind, Name: ui.NewSignal(c.Name), Change: ui.NewSignal(FormChange{}), category: c}
	}
	a.CategoriesState.CategoryForm.Set(f)
}

func (a *App) CategorySave() (Submission, bool) {
	f := a.CategoriesState.CategoryForm.Peek()
	if f == nil {
		return Submission{}, false
	}
	c := f.category
	c.Name = f.Name.Peek()
	if !f.Editing() {
		c = rules.Category{ID: NewID(), Kind: f.Kind, Name: f.Name.Peek(), Icon: "ellipsis", SortOrder: a.lastCategoryOrder(f.Kind) + 1}
	}
	return a.sendSettingsChange(f.Change, rules.SaveCategory{Category: c}, false)
}

func (a *App) CategoryArchive(archived bool) (Submission, bool) {
	f := a.CategoriesState.CategoryForm.Peek()
	if f == nil || !f.Editing() {
		return Submission{}, false
	}
	return a.archiveCategory(f.Change, f.category, archived)
}

func (a *App) CategorySetArchived(id string, archived bool) (Submission, bool) {
	c, ok := categoryOf(a.settings().Categories, id)
	if !ok {
		return Submission{}, false
	}
	return a.archiveCategory(a.CategoriesState.CategoriesChange, c, archived)
}

func (a *App) archiveCategory(change *ui.Signal[FormChange], c rules.Category, archived bool) (Submission, bool) {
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
	a.CategoriesState.SubcategoryForm.Set(a.subcategoryForm(id, categoryID))
}

func (a *App) EntryAddSubcategory() {
	e := a.EntryState.Entry.Peek()
	if e == nil || e.isSending() {
		return
	}
	kind := e.Kind.Peek()
	categoryID := e.CategoryID.Peek()
	if categoryID == "" {
		categoryID = a.firstCategory(kind)
	}
	if f := a.subcategoryForm("", categoryID); f != nil && f.Kind == kind {
		f.forEntry = true
		a.CategoriesState.SubcategoryForm.Set(f)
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
			Kind: sub.Kind, CategoryID: ui.NewSignal(sub.CategoryID), Name: ui.NewSignal(sub.Name),
			Icon: ui.NewSignal(sub.Icon), Swatch: ui.NewSignal(sub.Swatch),
			Archived: sub.Archived, System: sub.IsSystem, Note: systemNotes[sub.ID],
			Change: ui.NewSignal(FormChange{}), subcategory: sub, categories: s.Categories,
			subcategories: s.Subcategories,
		}
	}
	c, ok := categoryOf(s.Categories, categoryID)
	if !ok || c.Archived {
		return nil
	}
	return &SubcategoryForm{
		Kind: c.Kind, CategoryID: ui.NewSignal(c.ID), Name: ui.NewSignal(""),
		Icon: ui.NewSignal(c.Icon), Swatch: ui.NewSignal(CategorySwatch(s.Categories, c.ID)),
		Change: ui.NewSignal(FormChange{}), categories: s.Categories, subcategories: s.Subcategories,
	}
}

func (a *App) SubcategorySave() (Submission, bool) {
	f := a.CategoriesState.SubcategoryForm.Peek()
	if f == nil {
		return Submission{}, false
	}
	sub := f.subcategory
	sub.Name, sub.Icon, sub.Swatch = f.Name.Peek(), f.Icon.Peek(), f.Swatch.Peek()
	if !f.Editing() {
		sub.ID, sub.Kind = NewID(), f.Kind
	}
	catID := f.CategoryID.Peek()
	if !f.Editing() || sub.CategoryID != catID {
		sub.CategoryID, sub.SortOrder = catID, a.lastSubcategoryOrder(catID)+1
	}
	return a.sendSettingsChange(f.Change, rules.SaveSubcategory{Subcategory: sub}, f.forEntry)
}

func (a *App) SubcategoryArchive(archived bool) (Submission, bool) {
	f := a.CategoriesState.SubcategoryForm.Peek()
	if f == nil || !f.Editing() {
		return Submission{}, false
	}
	return a.setArchived(f.Change, f.subcategory, archived)
}

func (a *App) setArchived(change *ui.Signal[FormChange], sub rules.Subcategory, archived bool) (Submission, bool) {
	sub.Archived = archived
	return a.sendSettingsChange(change, rules.SaveSubcategory{Subcategory: sub}, false)
}

func (a *App) SubcategorySetArchived(id string, archived bool) (Submission, bool) {
	subs := a.settings().Subcategories
	i := slices.IndexFunc(subs, func(s rules.Subcategory) bool { return s.ID == id })
	if i < 0 {
		return Submission{}, false
	}
	return a.setArchived(a.CategoriesState.CategoriesChange, subs[i], archived)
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
	if id == "" {
		a.CategoriesState.TagForm.Set(&NameForm{Name: ui.NewSignal(""), Change: ui.NewSignal(FormChange{})})
		return
	}
	tags := a.settings().Tags
	if i := slices.IndexFunc(tags, func(t rules.Tag) bool { return t.ID == id }); i >= 0 {
		a.CategoriesState.TagForm.Set(&NameForm{Name: ui.NewSignal(tags[i].Name), Change: ui.NewSignal(FormChange{}), id: id})
		return
	}
	a.CategoriesState.TagForm.Set(nil)
}

func (a *App) EntryAddTag() {
	if a.EntryState.Entry.Peek() != nil {
		a.CategoriesState.TagForm.Set(&NameForm{Name: ui.NewSignal(""), Change: ui.NewSignal(FormChange{}), forEntry: true})
	}
}

func (a *App) TagSave() (Submission, bool) {
	f := a.CategoriesState.TagForm.Peek()
	if f == nil {
		return Submission{}, false
	}
	t := rules.Tag{ID: f.id, Name: f.Name.Peek()}
	if !f.Editing() {
		t.ID = NewID()
	}
	return a.sendSettingsChange(f.Change, rules.SaveTag{Tag: t}, f.forEntry)
}

func (a *App) OpenMerchantForm(id string) {
	if id == "" {
		a.CategoriesState.MerchantForm.Set(&NameForm{Name: ui.NewSignal(""), Change: ui.NewSignal(FormChange{})})
		return
	}
	merchants := a.settings().Merchants
	if i := slices.IndexFunc(merchants, func(m rules.Merchant) bool { return m.ID == id }); i >= 0 {
		a.CategoriesState.MerchantForm.Set(&NameForm{Name: ui.NewSignal(merchants[i].Name), Change: ui.NewSignal(FormChange{}), id: id})
		return
	}
	a.CategoriesState.MerchantForm.Set(nil)
}

func (a *App) MerchantSave() (Submission, bool) {
	f := a.CategoriesState.MerchantForm.Peek()
	if f == nil {
		return Submission{}, false
	}
	m := rules.Merchant{ID: f.id, Name: f.Name.Peek()}
	if !f.Editing() {
		m.ID = NewID()
	}
	return a.sendSettingsChange(f.Change, rules.SaveMerchant{Merchant: m}, f.forEntry)
}

func (a *App) CloseCategoryForms() {
	a.CategoriesState.CategoryForm.Set(nil)
	a.CategoriesState.SubcategoryForm.Set(nil)
	a.CategoriesState.TagForm.Set(nil)
	a.CategoriesState.MerchantForm.Set(nil)
}

func (a *App) closeCategoryForm(change *ui.Signal[FormChange]) {
	switch {
	case a.CategoriesState.CategoryForm.Peek() != nil && a.CategoriesState.CategoryForm.Peek().Change == change:
		a.CategoriesState.CategoryForm.Set(nil)
	case a.CategoriesState.SubcategoryForm.Peek() != nil && a.CategoriesState.SubcategoryForm.Peek().Change == change:
		a.CategoriesState.SubcategoryForm.Set(nil)
	case a.CategoriesState.TagForm.Peek() != nil && a.CategoriesState.TagForm.Peek().Change == change:
		a.CategoriesState.TagForm.Set(nil)
	case a.CategoriesState.MerchantForm.Peek() != nil && a.CategoriesState.MerchantForm.Peek().Change == change:
		a.CategoriesState.MerchantForm.Set(nil)
	}
}

func (a *App) sendSettingsChange(change *ui.Signal[FormChange], c rules.Change, forEntry bool) (Submission, bool) {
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
	if a.settingsReady.Peek() {
		s, _ := applied(a.settingsBase.Peek(), c)
		a.ApplySettings(s, a.subcategoryUses, a.merchantTagUses)
	}
	if e := a.EntryState.Entry.Peek(); forEntry && e != nil {
		switch c := c.(type) {
		case rules.SaveSubcategory:
			if sub := c.Subcategory; sub.Kind == e.Kind.Peek() {
				e.ChooseSubcategory(sub.ID)
			}
		case rules.SaveTag:
			if !slices.Contains(e.TagIDs.Peek(), c.Tag.ID) {
				e.ToggleTag(c.Tag.ID)
			}
		case rules.SaveMerchant:
			if e.Kind.Peek() != rules.KindTransfer {
				e.ChooseMerchant(c.Merchant.ID)
			}
		}
	}
}
