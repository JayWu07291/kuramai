package main

import (
	"fmt"
	"slices"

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

func (a *app) closeCategories() {
	a.state.CloseCategories()
	a.bump()
}

func (a *app) categoriesView() {
	ui.Column().Key("categories").Style(s.Width(s.Fill), s.Height(s.Fill),
		ui.Animate(enterExit("slide-in", "slide-out", ui.Transition{Pose: true})),
		s.Enter(s.TranslatePercent(100, 0)), s.Exit(s.TranslatePercent(100, 0))).Children(func() {
		a.pageBar("類別和標籤", a.closeCategories, a.addButton)
		a.categoriesContent()
	})
	a.subcategoryPage()
}

func (a *app) categoriesOverEntry() {
	ui.Show(func() bool {
		a.rev.Get()
		return a.state.CategoriesOpen
	}, func() {
		a.pushPage("categories", "類別和標籤", a.closeCategories, a.addButton, a.categoriesContent)
	})
}

func (a *app) kindList() screen.CategoryList {
	if a.state.CategoriesKind == rules.KindIncome {
		return a.state.Categories.Income
	}
	return a.state.Categories.Expense
}

var manageKeys = []string{string(rules.KindExpense), string(rules.KindIncome), "merchants", "tags"}

func (a *app) manageKey() string {
	a.rev.Get()
	switch a.manageTab.Get() {
	case manageMerchants:
		return "merchants"
	case manageTags:
		return "tags"
	}
	return string(a.state.CategoriesKind)
}

func (a *app) categoriesContent() {
	pg := newPager(ui.Untrack(a.manageKey))
	ui.Watch(a.manageKey, func(k, _ string) {
		if k != pg.current.Peek() {
			pg.jump(k)
		}
	})
	ui.Row().Key("tabs").Style(s.Width(s.Fill), s.Padding(4, pageX, 8), s.NoShrink(true)).Children(func() { a.manageTabs(pg) })
	a.offlineBanner()
	ui.Box().Key("manage-pages").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Position(s.Relative)).Children(func() {
		for _, key := range manageKeys {
			pg.page(key, nil, func() { a.managePage(pg, key) })
		}
	})
	a.categoryDialogs()
}

func (a *app) managePage(pg *pager, key string) {
	ui.ScrollView().Scrollbars(false).Key("list").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(bottomPad(8, 16))).Children(func() {
			pg.whileCurrent(key, a.rev.Get, func() {
				p := a.state.Categories
				switch key {
				case "tags":
					a.nameRows("標籤", tagIcon, p.Tags, p.TagUses, func(id string) {
						a.state.OpenTagForm(id)
						a.bump()
					})
				case "merchants":
					a.nameRows("店家", storeIcon, p.Merchants, p.MerchantUses, func(id string) {
						a.state.OpenMerchantForm(id)
						a.bump()
					})
				default:
					a.categorySections(a.kindList())
				}
			})
		})
	})
}

func (a *app) addButton() {
	ui.DynamicOn(a.manageTab.Get, func(tab manageTab) {
		accentColor := a.color(accent)
		switch tab {
		case manageTags:
			a.bareIcon("新增標籤", addIcon, 24, accentColor, func() {
				a.state.OpenTagForm("")
				a.bump()
			})
		case manageMerchants:
			a.bareIcon("新增店家", addIcon, 24, accentColor, func() {
				a.state.OpenMerchantForm("")
				a.bump()
			})
		default:
			open := ui.NewSignal(false)
			btn := a.bareIcon("新增", addIcon, 24, accentColor, func() { open.Set(!open.Peek()) })
			a.menu(btn, open, []menuItem{
				{label: "新增子類別", act: func() {
					list := a.kindList()
					first := ""
					if len(list.Categories) > 0 {
						first = list.Categories[0].ID
					}
					a.state.OpenSubcategoryForm("", first)
					a.bump()
				}},
				{label: "新增主類別", act: func() {
					a.state.OpenCategoryForm("", a.state.CategoriesKind)
					a.bump()
				}},
			})
		}
	})
}

type menuItem struct {
	label, note string
	off         bool
	act         func()
}

func (a *app) menu(anchor ui.Element, open *ui.Signal[bool], items []menuItem) {
	ui.Popover(anchor, open, func(panel ui.Element) {
		a.rounded(panel.Style(s.Width(240), s.Padding(8, 0), s.Background(s.Transparent), s.BorderWidth(0), s.Shadow(s.BoxShadow{}),
			ui.Animate(enterExit("grow-from-control", "menu-into-control", ui.Transition{Opacity: true, Pose: true})),
			s.Enter(s.Opacity(0), s.Scale(0.2)), s.Exit(s.Opacity(0), s.Scale(0.2))), surface, cardRadius)
		for _, it := range items {
			ui.Column().Key(it.label).Style(s.Width(s.Fill), s.MinHeight(tapTarget), s.Padding(8, 16), s.Justify(s.Center), s.Gap(4),
				s.Pressed(s.Background(s.Palette.SurfacePressed)), s.Dynamic(func() s.Attr {
					if it.off {
						return s.Opacity(0.4)
					}
					return s.Attr{}
				})).Role(ui.RoleMenuItem).Label(it.label).Disabled(it.off).Focusable().OnClick(func() {
				if it.off {
					return
				}
				open.Set(false)
				it.act()
			}).Children(func() {
				ui.Text(it.label).Style(s.FontSize(17))
				if it.note != "" {
					ui.Text(it.note).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				}
			})
		}
	})
}

func (a *app) manageTabs(pg *pager) {
	push := func(key string) {
		pg.push(key, direction(slices.Index(manageKeys, pg.current.Peek()), slices.Index(manageKeys, key)))
	}
	size := ui.Current().Size()
	width := func() float32 { return (size.Get().Width - 2*pageX - 8) / 4 }
	kindTab := func(k rules.Kind) segment {
		return segment{key: string(k), label: kindNames[k],
			on: func() bool {
				a.rev.Get()
				return a.manageTab.Get() == manageKind && a.state.CategoriesKind == k
			},
			pick: func() {
				push(string(k))
				a.manageTab.Set(manageKind)
				a.state.CategoriesKind = k
				a.bump()
			}}
	}
	nameTab := func(key, label string, tab manageTab) segment {
		return segment{key: key, label: label,
			on:   func() bool { return a.manageTab.Get() == tab },
			pick: func() { push(key); a.manageTab.Set(tab); a.bump() }}
	}
	a.segmented("種類", width, []segment{
		kindTab(rules.KindExpense), kindTab(rules.KindIncome),
		nameTab("merchants", "店家", manageMerchants), nameTab("tags", "標籤", manageTags),
	})
}

func groupHead(key, title string, first bool, trailing func()) {
	top := float32(16)
	if first {
		top = 0
	}
	ui.Row().Key(key).Style(s.Width(s.Fill), s.Height(40), s.Margin(top, 0, 0), s.Padding(0, 0, 0, 4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		sectionTitle(title).Style(s.Grow(1))
		if trailing != nil {
			trailing()
		}
	})
}

func (a *app) categorySections(list screen.CategoryList) {
	for i, g := range list.Categories {
		groupHead("head-"+g.ID, g.Name, i == 0, func() { a.categoryMenu(g) })
		a.card("card-"+g.ID, func() {
			if len(g.Subcategories) == 0 {
				ui.Row().Style(s.Width(s.Fill), s.Height(formRow), s.Padding(0, 16), s.Align(s.Center)).Children(func() {
					ui.Text("沒有子類別").Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
				})
			}
			for j, sub := range g.Subcategories {
				a.subcategoryRow(sub, "", j < len(g.Subcategories)-1)
			}
		})
	}
	archived := len(list.ArchivedCategories) + len(list.ArchivedSubcategories)
	if archived == 0 {
		return
	}
	groupHead("head-archived", "已封存", false, func() {
		ui.Row().Key("toggle-archived").Style(s.Height(40), s.Padding(0, 4), s.Gap(4), s.Align(s.Center)).
			Role(ui.RoleButton).Label("顯示已封存").Checked(a.showArchived.Get).Focusable().OnClick(func() { a.showArchived.Set(!a.showArchived.Peek()) }).Children(func() {
			ui.Text(fmt.Sprintf("%d 個", archived)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			ui.Icon(downIcon).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted), s.Rotate(func() float32 {
				if a.showArchived.Get() {
					return 180
				}
				return 0
			}), ui.Animate(&ui.Transition{Animation: motion("selection").animation(), Pose: true}))
		})
	})
	ui.Show(a.showArchived.Get, func() {
		a.card("card-archived", func() {
			n := 0
			for _, g := range list.ArchivedCategories {
				n++
				row := a.swipeRow(swipe{key: "swipe-" + g.ID, label: "取消封存 " + g.Name, text: "取消封存", icon: unarchiveIcon, line: lineIf(n < archived), act: func() {
					a.setCategoryArchived(g, false)
				}})
				a.fillRow(row, listItem{title: g.Name, detail: "主類別", icon: gridIcon, titleColor: a.color(func(r roles) s.Color { return r.TextMuted })})
			}
			for _, sub := range list.ArchivedSubcategories {
				n++
				a.subcategoryRow(sub, sub.CategoryName, n < archived)
			}
		})
	})
}

func lineIf(on bool) float32 {
	if on {
		return iconLine
	}
	return 0
}

func (a *app) categoryMenu(g screen.CategoryRow) {
	open := ui.NewSignal(false)
	btn := a.bareIcon(g.Name+"的動作", dotsIcon, 20, a.color(func(r roles) s.Color { return r.TextMuted }), func() { open.Set(!open.Peek()) })
	note := ""
	if !g.CanArchive {
		note = "含有系統子類別"
	}
	a.menu(btn, open, []menuItem{
		{label: "改名", act: func() {
			a.state.OpenCategoryForm(g.ID, "")
			a.bump()
		}},
		{label: "封存", note: note, off: !g.CanArchive, act: func() {
			a.setCategoryArchived(g, true)
		}},
	})
}

func (a *app) subcategoryRow(sub screen.SubcategoryRow, detail string, line bool) {
	text, icon := archiveText(sub.Archived, ""), archiveIcon
	if sub.Archived {
		icon = unarchiveIcon
	}
	if sub.System {
		text = "不能封存"
	}
	row := a.swipeRow(swipe{key: "swipe-" + sub.ID, label: text + " " + sub.Name, text: text, icon: icon, muted: sub.System, line: lineIf(line), act: func() {
		if !sub.System {
			a.swipeArchive(sub)
		}
	}})
	titleColor := a.color(func(r roles) s.Color {
		if sub.Archived {
			return r.TextMuted
		}
		return r.Text
	})
	a.fillRow(row, listItem{title: sub.Name, detail: detail, icon: categoryIcon(sub.Icon), iconColor: a.swatch(sub.Swatch), titleColor: titleColor,
		lock: sub.System, chevron: true, open: func() {
			a.state.OpenSubcategoryForm(sub.ID, "")
			a.bump()
		}})
}

func (a *app) nameRows(noun string, icon *ui.SVG, choices []screen.Choice, uses func(id string) int, open func(id string)) {
	if len(choices) == 0 {
		desc := "記帳時選了店家，就會列在這裡。"
		if noun == "標籤" {
			desc = "記帳時貼上標籤，之後可以用它找交易。"
		}
		a.emptyState(emptyPage, icon, "還沒有"+noun, desc, &emptyAction{label: "新增" + noun, do: func() { open("") }})
		return
	}
	ui.Row().Style(s.Height(8))
	a.card("names", func() {
		for i, ch := range choices {
			row := a.swipeRow(swipe{key: "swipe-" + ch.ID, label: "改名 " + ch.Name, text: "改名", icon: pencilIcon, line: lineIf(i < len(choices)-1), act: func() { open(ch.ID) }})
			a.fillRow(row, listItem{title: ch.Name, detail: fmt.Sprintf("用過 %d 次", uses(ch.ID)), icon: icon, chevron: true, open: func() { open(ch.ID) }}).Label(noun + " " + ch.Name)
		}
	})
}

type nameFormKey struct {
	noun    string
	editing bool
}

func (a *app) openNameForm() nameFormKey {
	a.rev.Get()
	switch {
	case a.state.CategoryForm != nil:
		return nameFormKey{"主類別", a.state.CategoryForm.Editing()}
	case a.state.TagForm != nil:
		return nameFormKey{"標籤", a.state.TagForm.Editing()}
	case a.state.MerchantForm != nil:
		return nameFormKey{"店家", a.state.MerchantForm.Editing()}
	}
	return nameFormKey{}
}

func (a *app) categoryDialogs() {
	ui.DynamicOn(a.openNameForm, func(key nameFormKey) {
		var name *string
		var change func() screen.FormChange
		var save func()
		switch key.noun {
		case "主類別":
			f := a.state.CategoryForm
			name, change, save = &f.Name, func() screen.FormChange { return f.Change }, a.saveCategory
		case "標籤":
			f := a.state.TagForm
			name, change, save = &f.Name, func() screen.FormChange { return f.Change }, a.saveTag
		case "店家":
			f := a.state.MerchantForm
			name, change, save = &f.Name, func() screen.FormChange { return f.Change }, a.saveMerchant
		default:
			return
		}
		open := ui.NewSignal(true)
		value := ui.NewSignal(*name)
		ui.Watch(value.Get, func(text, _ string) {
			if *name != text {
				*name = text
				a.bump()
			}
		})
		attempted := ""
		ui.Watch(open.Get, func(on, _ bool) {
			if !on && a.openNameForm() == key {
				a.state.CloseCategoryForms()
				a.bump()
			}
		})
		problem := func() string {
			a.rev.Get()
			if c := change(); c.State == screen.ChangeFailed && value.Get() == attempted {
				return "沒有存成：" + c.Error
			}
			return ""
		}
		a.nameDialog(open, formTitle(key.editing, key.noun), "名稱", value, problem, saveText(key.editing), func() {
			if !a.canChange(change()) {
				return
			}
			attempted = value.Peek()
			save()
		})
	})
}

func formTitle(editing bool, noun string) string {
	if editing {
		return "修改" + noun
	}
	return "新增" + noun
}
