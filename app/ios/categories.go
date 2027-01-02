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
	a.categories.manageTab.Set(manageKind)
	a.state.OpenCategories()
}

func (a *app) closeCategories() {
	a.state.CloseCategories()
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
	ui.Show(a.state.CategoriesState.CategoriesOpen.Get, func() {
		a.pushPage("categories", "類別和標籤", a.closeCategories, a.addButton, a.categoriesContent)
	})
}

func (a *app) kindList() screen.CategoryList {
	cats := a.state.CategoriesState.Categories.Peek()
	if a.state.CategoriesState.CategoriesKind.Peek() == rules.KindIncome {
		return cats.Income
	}
	return cats.Expense
}

var manageKeys = []string{string(rules.KindExpense), string(rules.KindIncome), "merchants", "tags"}

func (a *app) manageKey() string {
	switch a.categories.manageTab.Get() {
	case manageMerchants:
		return "merchants"
	case manageTags:
		return "tags"
	}
	return string(a.state.CategoriesState.CategoriesKind.Get())
}

func (a *app) categoriesContent() {
	pg := newPager(ui.Untrack(a.manageKey))
	ui.Watch(a.manageKey, func(k, _ string) {
		if k != pg.current.Peek() {
			pg.jump(k)
		}
	})
	ui.Row().Key("tabs").Style(s.Width(s.Fill), s.Padding(4, pageX, 8), s.NoShrink(true)).Children(func() { a.manageTabs(pg) })
	a.syncBanner()
	ui.Box().Key("manage-pages").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Position(s.Relative)).Children(func() {
		for _, key := range manageKeys {
			pg.page(key, nil, func() { a.managePage(key) })
		}
	})
	a.categoryDialogs()
}

func (a *app) managePage(key string) {
	ui.ScrollView().Scrollbars(false).Key("list").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(bottomPad(8, 16))).Children(func() {
			switch key {
			case "tags":
				a.nameRows("標籤", tagIcon,
					func() []screen.Choice { return a.state.CategoriesState.Categories.Get().Tags },
					func(id string) int { return a.state.CategoriesState.Categories.Get().TagUses(id) },
					a.state.OpenTagForm)
			case "merchants":
				a.nameRows("店家", storeIcon,
					func() []screen.Choice { return a.state.CategoriesState.Categories.Get().Merchants },
					func(id string) int { return a.state.CategoriesState.Categories.Get().MerchantUses(id) },
					a.state.OpenMerchantForm)
			case string(rules.KindIncome):
				a.categorySections(func() screen.CategoryList { return a.state.CategoriesState.Categories.Get().Income })
			default:
				a.categorySections(func() screen.CategoryList { return a.state.CategoriesState.Categories.Get().Expense })
			}
		})
	})
}

func (a *app) addButton() {
	ui.DynamicOn(a.categories.manageTab.Get, func(tab manageTab) {
		accentColor := a.color(accent)
		switch tab {
		case manageTags:
			a.bareIcon("新增標籤", addIcon, 24, accentColor, func() {
				a.state.OpenTagForm("")
			})
		case manageMerchants:
			a.bareIcon("新增店家", addIcon, 24, accentColor, func() {
				a.state.OpenMerchantForm("")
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
				}},
				{label: "新增主類別", act: func() {
					a.state.OpenCategoryForm("", a.state.CategoriesState.CategoriesKind.Peek())
				}},
			})
		}
	})
}

type menuItem struct {
	label, note string
	noteFn      func() string
	off         bool
	offFn       func() bool
	act         func()
}

func (a *app) menu(anchor ui.Element, open *ui.Signal[bool], items []menuItem) {
	ui.Popover(anchor, open, func(panel ui.Element) {
		a.rounded(panel.Style(s.Width(240), s.Padding(8, 0), s.Background(s.Transparent), s.BorderWidth(0), s.Shadow(s.BoxShadow{}),
			ui.Animate(enterExit("grow-from-control", "menu-into-control", ui.Transition{Opacity: true, Pose: true})),
			s.Enter(s.Opacity(0), s.Scale(0.2)), s.Exit(s.Opacity(0), s.Scale(0.2))), surface, cardRadius)
		for _, it := range items {
			isOff := func() bool {
				if it.offFn != nil {
					return it.offFn()
				}
				return it.off
			}
			ui.Column().Key(it.label).Style(s.Width(s.Fill), s.MinHeight(tapTarget), s.Padding(8, 16), s.Justify(s.Center), s.Gap(4),
				s.Pressed(s.Background(s.Palette.SurfacePressed)), s.Dynamic(func() s.Attr {
					if isOff() {
						return s.Opacity(0.4)
					}
					return s.Attr{}
				})).Role(ui.RoleMenuItem).Label(it.label).Disabled(isOff).Focusable().OnClick(func() {
				if ui.Untrack(isOff) {
					return
				}
				open.Set(false)
				it.act()
			}).Children(func() {
				ui.Text(it.label).Style(s.FontSize(17))
				if it.noteFn != nil {
					ui.Show(func() bool { return it.noteFn() != "" }, func() {
						ui.Text(it.noteFn).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
					})
				} else if it.note != "" {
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
				return a.categories.manageTab.Get() == manageKind && a.state.CategoriesState.CategoriesKind.Get() == k
			},
			pick: func() {
				push(string(k))
				a.categories.manageTab.Set(manageKind)
				a.state.CategoriesState.CategoriesKind.Set(k)
			}}
	}
	nameTab := func(key, label string, tab manageTab) segment {
		return segment{key: key, label: label,
			on:   func() bool { return a.categories.manageTab.Get() == tab },
			pick: func() { push(key); a.categories.manageTab.Set(tab) }}
	}
	a.segmented("種類", width, []segment{
		kindTab(rules.KindExpense), kindTab(rules.KindIncome),
		nameTab("merchants", "店家", manageMerchants), nameTab("tags", "標籤", manageTags),
	})
}

func groupHeadOf(key string, title func() string, first func() bool, trailing func()) {
	ui.Row().Key(key).Style(s.Width(s.Fill), s.Height(40),
		s.Margin(func() s.Edges {
			if first() {
				return s.Pad(0)
			}
			return s.Pad(16, 0, 0)
		}),
		s.Padding(0, 0, 0, 4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(title).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true), s.Grow(1))
		if trailing != nil {
			trailing()
		}
	})
}

func (a *app) categorySections(listFn func() screen.CategoryList) {
	ui.ForStore(func() []screen.CategoryRow { return listFn().Categories }, func(g screen.CategoryRow) string { return g.ID }, func(gSt *ui.Store[screen.CategoryRow]) {
		id := gSt.Peek().ID
		name := gSt.Select(func(g *screen.CategoryRow) string { return g.Name })
		first := func() bool {
			cats := listFn().Categories
			return len(cats) > 0 && cats[0].ID == id
		}
		subs := gSt.SelectFunc(func(g *screen.CategoryRow) []screen.SubcategoryRow { return g.Subcategories }, nil)
		groupHeadOf("head-"+id, name.Get, first, func() { a.categoryMenu(gSt) })
		a.card("card-"+id, func() {
			ui.Show(func() bool { return len(subs.Get()) == 0 }, func() {
				ui.Row().Style(s.Width(s.Fill), s.Height(formRow), s.Padding(0, 16), s.Align(s.Center)).Children(func() {
					ui.Text("沒有子類別").Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
				})
			})
			ui.ForStore(subs, func(sub screen.SubcategoryRow) string { return sub.ID }, func(subSt *ui.Store[screen.SubcategoryRow]) {
				subID := subSt.Peek().ID
				a.subcategoryRow(subSt, false, lineUnlessLast(subs.Get, func(sub screen.SubcategoryRow) string { return sub.ID }, subID, iconLine))
			})
		})
	})
	archivedCount := func() int {
		l := listFn()
		return len(l.ArchivedCategories) + len(l.ArchivedSubcategories)
	}
	ui.Show(func() bool { return archivedCount() > 0 }, func() {
		groupHeadOf("head-archived", func() string { return "已封存" }, func() bool { return false }, func() {
			ui.Row().Key("toggle-archived").Style(s.Height(tapTarget), s.Padding(0, 4), s.Gap(4), s.Align(s.Center)).
				Role(ui.RoleButton).Label("顯示已封存").Checked(a.categories.showArchived.Get).Focusable().
				OnClick(func() { a.categories.showArchived.Set(!a.categories.showArchived.Peek()) }).Children(func() {
				ui.Text(func() string { return fmt.Sprintf("%d 個", archivedCount()) }).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				ui.Icon(downIcon).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted), s.Rotate(func() float32 {
					if a.categories.showArchived.Get() {
						return 180
					}
					return 0
				}), ui.Animate(&ui.Transition{Animation: motion("selection").animation(), Pose: true}))
			})
		})
		ui.Show(a.categories.showArchived.Get, func() {
			a.card("card-archived", func() {
				ui.ForStore(func() []screen.CategoryRow { return listFn().ArchivedCategories }, func(g screen.CategoryRow) string { return g.ID }, func(gSt *ui.Store[screen.CategoryRow]) {
					id := gSt.Peek().ID
					name := gSt.Select(func(g *screen.CategoryRow) string { return g.Name })
					line := func() float32 {
						l := listFn()
						if len(l.ArchivedSubcategories) == 0 && len(l.ArchivedCategories) > 0 && l.ArchivedCategories[len(l.ArchivedCategories)-1].ID == id {
							return 0
						}
						return iconLine
					}
					row := a.swipeRow(swipe{
						key:     "swipe-" + id,
						labelFn: func() string { return "取消封存 " + name.Get() },
						text:    "取消封存",
						icon:    unarchiveIcon,
						lineFn:  line,
						act:     func() { a.setCategoryArchived(gSt.Peek(), false) },
					})
					a.fillRow(row, listItem{titleFn: name.Get, detail: "主類別", icon: gridIcon, titleColor: a.color(func(r roles) s.Color { return r.TextMuted })})
				})
				ui.ForStore(func() []screen.SubcategoryRow { return listFn().ArchivedSubcategories }, func(sub screen.SubcategoryRow) string { return sub.ID }, func(subSt *ui.Store[screen.SubcategoryRow]) {
					subID := subSt.Peek().ID
					a.subcategoryRow(subSt, true, lineUnlessLast(func() []screen.SubcategoryRow { return listFn().ArchivedSubcategories }, func(sub screen.SubcategoryRow) string { return sub.ID }, subID, iconLine))
				})
			})
		})
	})
}

func (a *app) categoryMenu(gSt *ui.Store[screen.CategoryRow]) {
	open := ui.NewSignal(false)
	name := gSt.Select(func(g *screen.CategoryRow) string { return g.Name })
	canArchive := gSt.Select(func(g *screen.CategoryRow) bool { return g.CanArchive })
	btn := a.bareIcon("動作", dotsIcon, 20, a.color(func(r roles) s.Color { return r.TextMuted }), func() { open.Set(!open.Peek()) }).
		Key("category-menu-" + gSt.Peek().ID).Label(func() string { return name.Get() + "的動作" })
	a.menu(btn, open, []menuItem{
		{label: "改名", act: func() {
			a.state.OpenCategoryForm(gSt.Peek().ID, "")
		}},
		{label: "封存",
			noteFn: func() string {
				if !canArchive.Get() {
					return "含有系統子類別"
				}
				return ""
			},
			offFn: func() bool { return !canArchive.Get() },
			act: func() {
				a.setCategoryArchived(gSt.Peek(), true)
			}},
	})
}

func (a *app) subcategoryRow(subSt *ui.Store[screen.SubcategoryRow], showCategory bool, line func() float32) {
	id := subSt.Peek().ID
	name := subSt.Select(func(sub *screen.SubcategoryRow) string { return sub.Name })
	iconName := subSt.Select(func(sub *screen.SubcategoryRow) string { return sub.Icon })
	swatch := subSt.Select(func(sub *screen.SubcategoryRow) int { return sub.Swatch })
	archived := subSt.Select(func(sub *screen.SubcategoryRow) bool { return sub.Archived })
	system := subSt.Select(func(sub *screen.SubcategoryRow) bool { return sub.System })
	catName := subSt.Select(func(sub *screen.SubcategoryRow) string { return sub.CategoryName })

	swipeText := func() string {
		if system.Get() {
			return "不能封存"
		}
		return archiveText(archived.Get(), "")
	}
	swipeIcon := func() *ui.SVG {
		if archived.Get() {
			return unarchiveIcon
		}
		return archiveIcon
	}
	row := a.swipeRow(swipe{
		key:     "swipe-" + id,
		labelFn: func() string { return swipeText() + " " + name.Get() },
		textFn:  swipeText,
		iconFn:  swipeIcon,
		mutedFn: system.Get,
		lineFn:  line,
		act: func() {
			if cur := subSt.Peek(); !cur.System {
				a.swipeArchive(cur)
			}
		},
	})
	titleColor := a.color(func(r roles) s.Color {
		if archived.Get() {
			return r.TextMuted
		}
		return r.Text
	})
	var detailFn func() string
	if showCategory {
		detailFn = catName.Get
	}
	a.fillRow(row, listItem{
		titleFn: name.Get, detailFn: detailFn,
		iconFn:    func() *ui.SVG { return categoryIcon(iconName.Get()) },
		iconColor: a.swatchOf(swatch.Get), titleColor: titleColor,
		lockFn: system.Get, chevron: true,
		open: func() { a.state.OpenSubcategoryForm(id, "") },
	})
}

func (a *app) nameRows(noun string, icon *ui.SVG, choices func() []screen.Choice, uses func(id string) int, open func(id string)) {
	ui.Show(func() bool { return len(choices()) == 0 }, func() {
		desc := "記帳時選了店家，就會列在這裡。"
		if noun == "標籤" {
			desc = "記帳時貼上標籤，之後可以用它找交易。"
		}
		a.emptyState(emptyPage, icon, "還沒有"+noun, desc, &emptyAction{label: "新增" + noun, do: func() { open("") }})
	})
	ui.Show(func() bool { return len(choices()) > 0 }, func() {
		ui.Row().Style(s.Height(8))
		a.card("names", func() {
			ui.ForStore(choices, func(c screen.Choice) string { return c.ID }, func(st *ui.Store[screen.Choice]) {
				id := st.Peek().ID
				name := st.Select(func(c *screen.Choice) string { return c.Name })
				row := a.swipeRow(swipe{
					key:     "swipe-" + id,
					labelFn: func() string { return "改名 " + name.Get() },
					text:    "改名",
					icon:    pencilIcon,
					lineFn:  lineUnlessLast(choices, func(c screen.Choice) string { return c.ID }, id, iconLine),
					act:     func() { open(id) },
				})
				a.fillRow(row, listItem{
					labelFn:  func() string { return noun + " " + name.Get() },
					titleFn:  name.Get,
					detailFn: func() string { return fmt.Sprintf("用過 %d 次", uses(id)) },
					icon:     icon, chevron: true,
					open: func() { open(id) },
				})
			})
		})
	})
}

type nameFormKey struct {
	noun    string
	editing bool
}

func (a *app) openNameForm() nameFormKey {
	switch {
	case a.state.CategoriesState.CategoryForm.Get() != nil:
		return nameFormKey{"主類別", a.state.CategoriesState.CategoryForm.Get().Editing()}
	case a.state.CategoriesState.TagForm.Get() != nil:
		return nameFormKey{"標籤", a.state.CategoriesState.TagForm.Get().Editing()}
	case a.state.CategoriesState.MerchantForm.Get() != nil:
		return nameFormKey{"店家", a.state.CategoriesState.MerchantForm.Get().Editing()}
	}
	return nameFormKey{}
}

func (a *app) categoryDialogs() {
	ui.DynamicOn(a.openNameForm, func(key nameFormKey) {
		var value *ui.Signal[string]
		var change *ui.Signal[screen.FormChange]
		var save func()
		switch key.noun {
		case "主類別":
			f := a.state.CategoriesState.CategoryForm.Peek()
			if f == nil {
				return
			}
			value, change, save = f.Name, f.Change, a.saveCategory
		case "標籤":
			f := a.state.CategoriesState.TagForm.Peek()
			if f == nil {
				return
			}
			value, change, save = f.Name, f.Change, a.saveTag
		case "店家":
			f := a.state.CategoriesState.MerchantForm.Peek()
			if f == nil {
				return
			}
			value, change, save = f.Name, f.Change, a.saveMerchant
		default:
			return
		}
		open := ui.NewSignal(true)
		attempted := ui.NewSignal("")
		ui.Watch(open.Get, func(on, _ bool) {
			if !on && ui.Untrack(a.openNameForm) == key {
				a.state.CloseCategoryForms()
			}
		})
		problem := func() string {
			if c := change.Get(); c.State == screen.ChangeFailed && value.Get() == attempted.Get() {
				return "沒有存成：" + c.Error
			}
			return ""
		}
		a.nameDialog(open, formTitle(key.editing, key.noun), "名稱", value, problem, saveText(key.editing), func() {
			if !a.canChange(change.Peek()) {
				return
			}
			attempted.Set(value.Peek())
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
