package main

import (
	"regexp"
	"strconv"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

type manageTab int

const (
	manageKind manageTab = iota
	manageTags
	manageMerchants
)

func (a *app) openCategories() {
	a.manageTab = manageKind
	a.state.OpenCategories()
}

func (a *app) categoriesView(c *ui.Context) {
	t := c.Theme()
	if a.state.Categories.NeedsRead() {
		a.readCategories()
	}
	p := a.state.Categories
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1)).Padding(t.Space(1), t.Space(2)).Children(func() {
			if iconButton(c.Key("back"), "返回", previousIcon).Clicked() {
				a.state.CloseCategories()
			}
			ui.Text(c, "分類").FontSize(28).Bold()
			ui.Spacer(c)
			if p.Loading {
				ui.Row(c).Width(44).Height(44).Justify(ui.Center).AlignItems(ui.Center).Children(func() { ui.Spinner(c).Label("讀取中") })
			} else if iconButton(c.Key("reread"), "重新讀取", refreshIcon).Clicked() {
				a.rereadCategories()
			}
		})
		ui.Row(c.Key("tabs")).FillWidth().Justify(ui.Center).Gap(t.Space(4)).Children(func() { a.manageTabs(c) })
		ui.Divider(c)
		readError(c, p.Error, p.Loaded)
		offlineNote(c, a.state.CanChangeCategories(), "離線中：修改分類、標籤和店家需要連線")
		ui.Scroll(c.Key("list")).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
			switch a.manageTab {
			case manageTags:
				a.nameRows(c.Key("tags"), "標籤", p.Content.Tags, a.state.OpenTagForm)
			case manageMerchants:
				a.nameRows(c.Key("merchants"), "店家", p.Content.Merchants, a.state.OpenMerchantForm)
			default:
				list := p.Content.Expense
				if a.state.CategoriesKind == rules.KindIncome {
					list = p.Content.Income
				}
				a.categoryList(c.Key(a.state.CategoriesKind), list)
			}
		})
	})
	a.categorySheets(c.Key("sheets"))
}

func (a *app) manageTabs(c *ui.Context) {
	t := c.Theme()
	tab := func(key, name string, on bool, choose func()) {
		k := c.Key(key)
		el := ui.Column(k).Height(44).Justify(ui.Center).AlignItems(ui.Center).Gap(t.Space(1)).Padding(0, t.Space(2)).
			Role(ui.RoleTab).Label(name).Selected(on).Background(ui.Color{}).Focusable()
		el.Children(func() {
			color := t.TextMuted
			if on {
				color = t.Accent
			}
			text := ui.Text(k, name).FontSize(17).TextColor(color)
			if on {
				text.Bold()
			}
			bar := ui.Row(k).Width(28).Height(2)
			if on {
				bar.Background(t.Accent)
			}
		})
		if el.Clicked() {
			choose()
		}
	}
	for _, kind := range []rules.Kind{rules.KindExpense, rules.KindIncome} {
		tab(string(kind), kindNames[kind], a.manageTab == manageKind && a.state.CategoriesKind == kind, func() {
			a.manageTab, a.state.CategoriesKind = manageKind, kind
		})
	}
	tab("tags", "標籤", a.manageTab == manageTags, func() { a.manageTab = manageTags })
	tab("merchants", "店家", a.manageTab == manageMerchants, func() { a.manageTab = manageMerchants })
}

func (a *app) categoryList(c *ui.Context, list screen.CategoryList) {
	t := c.Theme()
	online := a.state.CanChangeCategories()
	for _, g := range list.Categories {
		k := c.Key(g.ID)
		a.categoryHeader(k, g, false)
		for _, s := range g.Subcategories {
			a.subcategoryRow(k.Key(s.ID), s, s.Note)
		}
		ui.Column(k).FillWidth().Padding(t.Space(2), t.Space(4)).Children(func() {
			if ui.Button(k, "").Label("在「" + g.Name + "」新增子類別").FillWidth().Height(44).Disabled(!online).Children(func() {
				ui.Row(k).Gap(t.Space(2)).AlignItems(ui.Center).Children(func() {
					ui.Icon(k, addIcon).FontSize(17).TextColor(t.TextMuted)
					ui.Text(k, "新增子類別").TextColor(t.TextMuted)
				})
			}).Clicked() {
				a.state.OpenSubcategoryForm("", g.ID)
			}
		})
	}
	ui.Column(c).FillWidth().Padding(t.Space(3), t.Space(4)).Children(func() {
		if ui.Button(c, "新增主類別").FillWidth().Height(44).Disabled(!online).Clicked() {
			a.formArchived, a.formArchivable = false, true
			a.state.OpenCategoryForm("", a.state.CategoriesKind)
		}
	})
	if len(list.ArchivedCategories)+len(list.ArchivedSubcategories) == 0 {
		return
	}
	ui.Text(c, "已封存").FontSize(13).TextColor(t.TextMuted).Padding(t.Space(4), t.Space(4), t.Space(1))
	for _, g := range list.ArchivedCategories {
		a.categoryHeader(c.Key("archived-"+g.ID), g, true)
	}
	for _, s := range list.ArchivedSubcategories {
		a.subcategoryRow(c.Key("archived-"+s.ID), s, s.CategoryName)
	}
}

func (a *app) categoryHeader(c *ui.Context, g screen.CategoryRow, archived bool) {
	t := c.Theme()
	ui.Row(c).FillWidth().MinHeight(44).AlignItems(ui.Center).Gap(t.Space(2)).Padding(t.Space(3), t.Space(4), t.Space(1)).
		Role(ui.RoleButton).Label("主類別 " + g.Name).Focusable().OnClick(func() {
		a.formArchived, a.formArchivable = archived, g.CanArchive
		a.state.OpenCategoryForm(g.ID, "")
	}).Children(func() {
		ui.Text(c, g.Name).FontSize(13).TextColor(t.TextMuted).Grow(1)
		if archived {
			ui.Text(c, "主類別").FontSize(13).TextColor(t.TextMuted)
		}
		ui.Icon(c, nextIcon).FontSize(17).TextColor(t.TextMuted)
	})
	ui.Divider(c)
}

func (a *app) subcategoryRow(c *ui.Context, s screen.SubcategoryRow, note string) {
	t := c.Theme()
	ui.Row(c).FillWidth().MinHeight(56).AlignItems(ui.Center).Gap(t.Space(3)).Padding(t.Space(2), t.Space(4)).
		Role(ui.RoleButton).Label(s.Name).Focusable().OnClick(func() { a.state.OpenSubcategoryForm(s.ID, "") }).Children(func() {
		ui.Icon(c, categoryIcon(s.Icon)).FontSize(24).TextColor(colorOf(t, s.Color)).Shrink(0)
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(t.Space(0.5)).Children(func() {
			ui.Text(c, s.Name).FontSize(17)
			if note != "" {
				ui.Text(c, note).FontSize(13).TextColor(t.TextMuted)
			}
		})
		ui.Icon(c, nextIcon).FontSize(17).TextColor(t.TextMuted).Shrink(0)
	})
	ui.Divider(c)
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func colorOf(t *ui.Theme, color string) ui.Color {
	if hexColor.MatchString(color) {
		return ui.Hex(color)
	}
	return t.Text
}

func (a *app) nameRows(c *ui.Context, noun string, choices []screen.Choice, open func(id string)) {
	t := c.Theme()
	ui.Column(c).FillWidth().Padding(t.Space(3), t.Space(4)).Children(func() {
		if ui.Button(c, "新增"+noun).FillWidth().Height(44).Disabled(!a.state.CanChangeCategories()).Clicked() {
			open("")
		}
	})
	if len(choices) == 0 {
		ui.Text(c, "還沒有"+noun).TextColor(t.TextMuted).Padding(t.Space(3), t.Space(4))
	}
	for _, ch := range choices {
		k := c.Key(ch.ID)
		ui.Row(k).FillWidth().MinHeight(44).AlignItems(ui.Center).Padding(t.Space(3), t.Space(4)).
			Role(ui.RoleButton).Label(noun + " " + ch.Name).Focusable().OnClick(func() { open(ch.ID) }).Children(func() {
			ui.Text(k, ch.Name).FontSize(17).Grow(1)
			ui.Icon(k, nextIcon).FontSize(17).TextColor(t.TextMuted)
		})
		ui.Divider(k)
	}
}

func (a *app) categorySheets(c *ui.Context) {
	s := &a.state
	online := s.CanChangeCategories()
	switch {
	case s.CategoryForm != nil:
		f := s.CategoryForm
		title := "新增主類別"
		if f.Editing() {
			title = "主類別設定"
		}
		bottomSheet(c, title, s.CloseCategoryForms, func() {
			nameField(c.Key("name"), &f.Name)
			formActions(c.Key("actions"), f.Change, online, saveText(f.Editing()), f.Name != "", a.saveCategory)
			if f.Editing() && (a.formArchivable || a.formArchived) {
				archiveButton(c, a.formArchived, "這個主類別", a.canChange(f.Change), a.archiveCategory)
			}
		})
	case s.SubcategoryForm != nil:
		f := s.SubcategoryForm
		title := "新增子類別"
		if f.Editing() {
			title = "子類別設定"
		}
		bottomSheet(c, title, s.CloseCategoryForms, func() { a.subcategoryForm(c, f) })
	case s.TagForm != nil:
		a.nameSheet(c, "標籤", s.TagForm, a.saveTag)
	case s.MerchantForm != nil:
		a.nameSheet(c, "店家", s.MerchantForm, a.saveMerchant)
	}
}

func saveText(editing bool) string {
	if editing {
		return "儲存"
	}
	return "新增"
}

func archiveButton(c *ui.Context, archived bool, what string, enabled bool, archive func(bool)) {
	t := c.Theme()
	b := ui.Button(c, archiveText(archived, what)).FillWidth().Height(44).Disabled(!enabled)
	if !archived {
		b.TextColor(t.Danger)
	}
	if b.Clicked() {
		archive(!archived)
	}
}

func (a *app) nameSheet(c *ui.Context, noun string, f *screen.NameForm, save func()) {
	title := "新增" + noun
	if f.Editing() {
		title = noun + "改名"
	}
	bottomSheet(c, title, a.state.CloseCategoryForms, func() {
		nameField(c.Key("name"), &f.Name)
		formActions(c.Key("actions"), f.Change, a.state.CanChangeCategories(), saveText(f.Editing()), f.Name != "", save)
	})
}

func (a *app) subcategoryForm(c *ui.Context, f *screen.SubcategoryForm) {
	t := c.Theme()
	if f.Note != "" {
		ui.Text(c, f.Note).FontSize(13).TextColor(t.TextMuted)
	}
	nameField(c.Key("name"), &f.Name)
	chips(c.Key("category"), "主類別", f.Categories(), func(id string) bool { return id == f.CategoryID }, f.ChooseCategory, nil)
	ui.Column(c).FillWidth().Gap(t.Space(1)).Children(func() {
		label(c, "圖示")
		ui.Grid(c).Columns(6).Gap(t.Space(1)).FillWidth().Children(func() {
			for _, code := range rules.Icons {
				k := c.Key("icon-" + code)
				on := code == f.Icon
				if ui.Toggle(k, &on, "").Label("圖示 " + code).FillWidth().Height(44).Children(func() {
					ui.Icon(k, categoryIcon(code)).FontSize(24).TextColor(colorOf(t, f.Color))
				}).Changed() {
					f.Icon = code
				}
			}
		})
	})
	ui.Column(c).FillWidth().Gap(t.Space(1)).Children(func() {
		label(c, "顏色")
		ui.Row(c).FillWidth().Wrap().Gap(t.Space(1)).Children(func() {
			for i, color := range rules.Colors {
				k := c.Key("color-" + color)
				on := color == f.Color
				if ui.Toggle(k, &on, "").Label(colorName(i)).Width(44).Height(44).Children(func() {
					ui.Row(k).Width(24).Height(24).Radius(12).Background(ui.Hex(color))
				}).Changed() {
					f.Color = color
				}
			}
		})
	})
	formActions(c.Key("actions"), f.Change, a.state.CanChangeCategories(), saveText(f.Editing()), f.Name != "", a.saveSubcategory)
	if f.Editing() && !f.System {
		archiveButton(c, f.Archived, "這個子類別", a.canChange(f.Change), a.archiveSubcategory)
	}
}

func colorName(i int) string {
	return "顏色 " + strconv.Itoa(i+1)
}

func (a *app) canChange(change screen.FormChange) bool {
	return a.state.CanChangeCategories() && change.State != screen.ChangeSending
}
