package main

import (
	"strconv"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type manageTab int

const (
	manageKind manageTab = iota
	manageTags
	manageMerchants
)

func (a *app) openCategories() {
	a.initSignals()
	a.manageTab.Set(manageKind)
	a.state.OpenCategories()
	a.bump()
}

func (a *app) categoriesView() {
	t := ui.Untrack(ui.Current().Theme)
	ui.Watch(a.rev.Get, func(_, _ int) {
		if a.state.Categories.NeedsRead() {
			a.readCategories()
			a.bump()
		}
	})
	ui.Column().Key("categories").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(1)), s.Padding(t.Space(1), t.Space(2))).Children(func() {
			iconButton("返回", previousIcon).Key("back").OnClick(func() {
				a.state.CloseCategories()
				a.bump()
			})
			ui.Text("分類").Style(s.FontSize(28), s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Show(func() bool {
				a.rev.Get()
				return a.state.Categories.Loading
			}, func() {
				ui.Row().Style(s.Width(44), s.Height(44), s.Justify(s.Center), s.Align(s.Center)).Children(func() { ui.Spinner().Label("讀取中") })
			}, func() {
				iconButton("重新讀取", refreshIcon).Key("refresh").OnClick(func() {
					a.rereadCategories()
				})
			})
		})
		ui.Row().Key("tabs").Style(s.Width(s.Fill), s.Justify(s.Center), s.Gap(t.Space(4))).Children(func() { a.manageTabs() })
		ui.Divider()
		ui.Dynamic(func() {
			a.rev.Get()
			p := a.state.Categories
			readError(p.Error, p.Loaded)
		})
		ui.ScrollView().Key("list").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			ui.Dynamic(func() {
				a.rev.Get()
				tab := a.manageTab.Get()
				p := a.state.Categories
				switch tab {
				case manageTags:
					a.nameRows("標籤", p.Content.Tags, func(id string) {
						a.state.OpenTagForm(id)
						a.bump()
					})
				case manageMerchants:
					a.nameRows("店家", p.Content.Merchants, func(id string) {
						a.state.OpenMerchantForm(id)
						a.bump()
					})
				default:
					list := p.Content.Expense
					if a.state.CategoriesKind == rules.KindIncome {
						list = p.Content.Income
					}
					a.categoryList(list)
				}
			})
		})
	})
	a.categorySheets()
}

func (a *app) manageTabs() {
	t := ui.Untrack(ui.Current().Theme)
	tab := func(key, name string, active func() bool, choose func()) {
		el := ui.Column().Key(key).Style(s.Height(44), s.Justify(s.Center), s.Align(s.Center), s.Gap(t.Space(1)), s.Padding(0, t.Space(2)), s.Background(s.Transparent)).
			Role(ui.RoleTab).Label(name).Selected(active).Focusable()
		el.Children(func() {
			ui.Text(name).Style(s.FontSize(17), s.Dynamic(func() s.Attr {
				if active() {
					return s.Of(s.TextColor(s.Palette.Accent), s.FontWeight(s.Bold))
				}
				return s.TextColor(s.Palette.TextMuted)
			}))
			ui.Row().Style(s.Width(28), s.Height(2), s.Dynamic(func() s.Attr {
				if active() {
					return s.Background(s.Palette.Accent)
				}
				return s.Attr{}
			}))
		})
		el.OnClick(choose)
	}
	for _, kind := range []rules.Kind{rules.KindExpense, rules.KindIncome} {
		tab(string(kind), kindNames[kind], func() bool {
			a.rev.Get()
			return a.manageTab.Get() == manageKind && a.state.CategoriesKind == kind
		}, func() {
			a.manageTab.Set(manageKind)
			a.state.CategoriesKind = kind
			a.bump()
		})
	}
	tab("tags", "標籤", func() bool { return a.manageTab.Get() == manageTags }, func() {
		a.manageTab.Set(manageTags)
		a.bump()
	})
	tab("merchants", "店家", func() bool { return a.manageTab.Get() == manageMerchants }, func() {
		a.manageTab.Set(manageMerchants)
		a.bump()
	})
}

func (a *app) categoryList(list screen.CategoryList) {
	t := ui.Current().Theme()
	online := a.state.CanChangeCategories()
	for _, g := range list.Categories {
		a.categoryHeader(g, false)
		for _, sub := range g.Subcategories {
			a.subcategoryRow(sub, sub.Note)
		}
		ui.Column().Key("add-sub-"+g.ID).Style(s.Width(s.Fill), s.Padding(t.Space(2), t.Space(4))).Children(func() {
			ui.Button("").Label("在「"+g.Name+"」新增子類別").Style(s.Width(s.Fill), s.Height(44)).Disabled(!online).Children(func() {
				ui.Row().Style(s.Gap(t.Space(2)), s.Align(s.Center)).Children(func() {
					ui.Icon(addIcon).Style(s.FontSize(17), s.TextColor(s.Palette.TextMuted))
					ui.Text("新增子類別").Style(s.TextColor(s.Palette.TextMuted))
				})
			}).OnClick(func() {
				a.state.OpenSubcategoryForm("", g.ID)
				a.bump()
			})
		})
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(t.Space(3), t.Space(4))).Children(func() {
		ui.Button("新增主類別").Style(s.Width(s.Fill), s.Height(44)).Disabled(!online).OnClick(func() {
			a.formArchived, a.formArchivable = false, true
			a.state.OpenCategoryForm("", a.state.CategoriesKind)
			a.bump()
		})
	})
	if len(list.ArchivedCategories)+len(list.ArchivedSubcategories) == 0 {
		return
	}
	ui.Text("已封存").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Padding(t.Space(4), t.Space(4), t.Space(1)))
	for _, g := range list.ArchivedCategories {
		a.categoryHeader(g, true)
	}
	for _, sub := range list.ArchivedSubcategories {
		a.subcategoryRow(sub, sub.CategoryName)
	}
}

func (a *app) categoryHeader(g screen.CategoryRow, archived bool) {
	t := ui.Current().Theme()
	ui.Row().Key("cat-"+g.ID).Style(s.Width(s.Fill), s.MinHeight(44), s.Align(s.Center), s.Gap(t.Space(2)), s.Padding(t.Space(3), t.Space(4), t.Space(1))).
		Role(ui.RoleButton).Label("主類別 " + g.Name).Focusable().OnClick(func() {
		a.formArchived, a.formArchivable = archived, g.CanArchive
		a.state.OpenCategoryForm(g.ID, "")
		a.bump()
	}).Children(func() {
		ui.Text(g.Name).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Grow(1))
		if archived {
			ui.Text("主類別").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		}
		ui.Icon(nextIcon).Style(s.FontSize(17), s.TextColor(s.Palette.TextMuted))
	})
	ui.Divider().Key("div-cat-" + g.ID)
}

func (a *app) subcategoryRow(sub screen.SubcategoryRow, note string) {
	t := ui.Current().Theme()
	ui.Row().Key("sub-"+sub.ID).Style(s.Width(s.Fill), s.MinHeight(56), s.Align(s.Center), s.Gap(t.Space(3)), s.Padding(t.Space(2), t.Space(4))).
		Role(ui.RoleButton).Label(sub.Name).Focusable().OnClick(func() {
		a.state.OpenSubcategoryForm(sub.ID, "")
		a.bump()
	}).Children(func() {
		ui.Icon(categoryIcon(sub.Icon)).Style(s.FontSize(24), s.TextColor(colorOf(sub.Swatch)), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(t.Space(0.5))).Children(func() {
			ui.Text(sub.Name).Style(s.FontSize(17))
			if note != "" {
				ui.Text(note).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			}
		})
		ui.Icon(nextIcon).Style(s.FontSize(17), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
	})
	ui.Divider().Key("div-sub-" + sub.ID)
}

var swatches = []string{"#e6a078", "#d99cc8", "#af98e1", "#62abe7", "#5ac7c8", "#68c7b0", "#76c598", "#dfb76f", "#e88081", "#98acb3"}

func colorOf(swatch int) s.Color {
	if swatch >= 1 && swatch <= len(swatches) {
		return s.Hex(swatches[swatch-1])
	}
	return s.Palette.Text
}

func (a *app) nameRows(noun string, choices []screen.Choice, open func(id string)) {
	t := ui.Current().Theme()
	ui.Column().Style(s.Width(s.Fill), s.Padding(t.Space(3), t.Space(4))).Children(func() {
		ui.Button("新增"+noun).Style(s.Width(s.Fill), s.Height(44)).Disabled(!a.state.CanChangeCategories()).OnClick(func() {
			open("")
		})
	})
	if len(choices) == 0 {
		ui.Text("還沒有"+noun).Style(s.TextColor(s.Palette.TextMuted), s.Padding(t.Space(3), t.Space(4)))
	}
	for _, ch := range choices {
		ui.Row().Key(ch.ID).Style(s.Width(s.Fill), s.MinHeight(44), s.Align(s.Center), s.Padding(t.Space(3), t.Space(4))).
			Role(ui.RoleButton).Label(noun + " " + ch.Name).Focusable().OnClick(func() { open(ch.ID) }).Children(func() {
			ui.Text(ch.Name).Style(s.FontSize(17), s.Grow(1))
			ui.Icon(nextIcon).Style(s.FontSize(17), s.TextColor(s.Palette.TextMuted))
		})
		ui.Divider().Key("div-" + ch.ID)
	}
}

func (a *app) categorySheetKey() string {
	a.rev.Get()
	switch {
	case a.state.CategoryForm != nil:
		if a.state.CategoryForm.Editing() {
			return "cat-edit"
		}
		return "cat-new"
	case a.state.SubcategoryForm != nil:
		if a.state.SubcategoryForm.Editing() {
			return "sub-edit"
		}
		return "sub-new"
	case a.state.TagForm != nil:
		if a.state.TagForm.Editing() {
			return "tag-edit"
		}
		return "tag-new"
	case a.state.MerchantForm != nil:
		if a.state.MerchantForm.Editing() {
			return "merchant-edit"
		}
		return "merchant-new"
	}
	return ""
}

func (a *app) categorySheets() {
	closeForms := func() {
		a.state.CloseCategoryForms()
		a.bump()
	}
	ui.DynamicOn(a.categorySheetKey, func(key string) {
		switch key {
		case "cat-new", "cat-edit":
			f := a.state.CategoryForm
			if f == nil {
				return
			}
			title := "新增主類別"
			if f.Editing() {
				title = "主類別設定"
			}
			bottomSheet(title, closeForms, func() {
				nameField(&f.Name, a.rev, a.bump)
				ui.Dynamic(func() {
					a.rev.Get()
					f := a.state.CategoryForm
					if f == nil {
						return
					}
					online := a.state.CanChangeCategories()
					formActions(f.Change, online, saveText(f.Editing()), f.Name != "", a.saveCategory)
					if f.Editing() && (a.formArchivable || a.formArchived) {
						archiveButton(a.formArchived, "這個主類別", a.canChange(f.Change), a.archiveCategory)
					}
				})
			})
		case "sub-new", "sub-edit":
			f := a.state.SubcategoryForm
			if f == nil {
				return
			}
			title := "新增子類別"
			if f.Editing() {
				title = "子類別設定"
			}
			bottomSheet(title, closeForms, func() { a.subcategoryForm() })
		case "tag-new", "tag-edit":
			if a.state.TagForm != nil {
				a.nameSheet("標籤", a.state.TagForm, a.saveTag)
			}
		case "merchant-new", "merchant-edit":
			if a.state.MerchantForm != nil {
				a.nameSheet("店家", a.state.MerchantForm, a.saveMerchant)
			}
		}
	})
}

func saveText(editing bool) string {
	if editing {
		return "儲存"
	}
	return "新增"
}

func archiveButton(archived bool, what string, enabled bool, archive func(bool)) {
	btn := ui.Button(archiveText(archived, what))
	if !archived {
		btn.Style(s.Width(s.Fill), s.Height(44), s.TextColor(s.Palette.Danger))
	} else {
		btn.Style(s.Width(s.Fill), s.Height(44))
	}
	btn.Disabled(!enabled).OnClick(func() {
		archive(!archived)
	})
}

func (a *app) nameSheet(noun string, f *screen.NameForm, save func()) {
	title := "新增" + noun
	if f.Editing() {
		title = noun + "改名"
	}
	bottomSheet(title, func() {
		a.state.CloseCategoryForms()
		a.bump()
	}, func() {
		nameField(&f.Name, a.rev, a.bump)
		ui.Dynamic(func() {
			a.rev.Get()
			formActions(f.Change, a.state.CanChangeCategories(), saveText(f.Editing()), f.Name != "", save)
		})
	})
}

func (a *app) subcategoryForm() {
	f := a.state.SubcategoryForm
	if f == nil {
		return
	}
	if f.Note != "" {
		ui.Text(f.Note).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	}
	nameField(&f.Name, a.rev, a.bump)
	ui.Dynamic(func() {
		a.rev.Get()
		t := ui.Current().Theme()
		f := a.state.SubcategoryForm
		if f == nil {
			return
		}
		chips("主類別", f.Categories(), func(id string) bool { return id == f.CategoryID }, func(id string) {
			f.ChooseCategory(id)
			a.bump()
		}, nil)
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(1))).Children(func() {
			label("圖示")
			ui.Box().Style(s.Columns(s.Repeat(6, s.Fr(1))), s.Gap(t.Space(1)), s.Width(s.Fill)).Children(func() {
				for _, code := range rules.Icons {
					on := ui.NewSignal(code == f.Icon)
					ui.Toggle(on, "").Key("icon-"+code).Label("圖示 "+code).Style(s.Width(s.Fill), s.Height(44)).Children(func() {
						ui.Icon(categoryIcon(code)).Style(s.FontSize(24), s.TextColor(colorOf(f.Swatch)))
					}).OnChange(func() {
						f.Icon = code
						a.bump()
					})
				}
			})
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(1))).Children(func() {
			label("顏色")
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(t.Space(1))).Children(func() {
				for i, color := range swatches {
					on := ui.NewSignal(i+1 == f.Swatch)
					ui.Toggle(on, "").Key("color-"+color).Label(colorName(i)).Style(s.Width(44), s.Height(44)).Children(func() {
						ui.Row().Style(s.Width(24), s.Height(24), s.Radius(12), s.Background(s.Hex(color)))
					}).OnChange(func() {
						f.Swatch = i + 1
						a.bump()
					})
				}
			})
		})
		formActions(f.Change, a.state.CanChangeCategories(), saveText(f.Editing()), f.Name != "", a.saveSubcategory)
		if f.Editing() && !f.System {
			archiveButton(f.Archived, "這個子類別", a.canChange(f.Change), a.archiveSubcategory)
		}
	})
}

func colorName(i int) string {
	return "顏色 " + strconv.Itoa(i+1)
}

func (a *app) canChange(change screen.FormChange) bool {
	return a.state.CanChangeCategories() && change.State != screen.ChangeSending
}
