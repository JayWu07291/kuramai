package main

import (
	"slices"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var kindNames = map[rules.Kind]string{rules.KindExpense: "支出", rules.KindIncome: "收入", rules.KindTransfer: "轉帳"}

const formSpace = 520

func (a *app) entryView() {
	a.kindPager = newPager(string(ui.Untrack(a.entryKind)))
	ui.Watch(a.entryKind, func(k, _ rules.Kind) {
		if k != "" && string(k) != a.kindPager.current.Peek() {
			a.kindPager.jump(string(k))
		}
	})
	ui.Watch(a.rev.Get, func(_, _ int) {
		e := a.state.Entry
		if e == nil {
			return
		}
		if id, ok := e.ItemsWanted(); ok {
			a.readItems(id)
		}
		if currency, date, ok := e.RateWanted(); ok {
			a.readRate(currency, date)
		}
	})
	ui.Column().Key("entry").Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Children(func() {
		a.entryBar()
		a.entryMessages()
		ui.Box().Key("kind-pages").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Position(s.Relative)).Children(func() {
			for _, k := range entryKinds {
				key := string(k)
				a.kindPager.page(key, nil, func() {
					ui.Box().Key("upper").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
						a.kindBody(key, func(e *screen.Entry) {
							ui.ScrollView().Scrollbars(false).Key("grid-scroll").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
								if e.Kind == rules.KindTransfer {
									a.transferCells(e)
								} else {
									a.subcategoryGrid(e)
								}
								ui.Column().Key("under-form").Style(s.Width(s.Fill), s.Height(formSpace), s.NoShrink(true))
							})
						})
					})
					a.entryForm(key)
					a.entryPad(key)
				})
			}
		})
	})
	a.deleteDialog()
	a.entrySheets()
	a.currencyDialog()
	a.dateDialog()
	a.categoriesOverEntry()
	a.subcategoryPage()
}

func (a *app) entryBar() {
	ui.Row().Key("entry-bar").Style(s.Width(s.Fill), s.Height(topBarHeight), s.Align(s.Center), s.Padding(0, 4), s.NoShrink(true)).Children(func() {
		ui.Row().Style(s.Width(64), s.Height(tapTarget), s.Align(s.Center)).Children(func() {
			a.bareIcon("關閉", closeIcon, 24, nil, func() {
				a.state.CloseEntry()
				a.bump()
			})
		})
		ui.Row().Style(s.Grow(1), s.Basis(0), s.Justify(s.Center)).Children(func() { a.kindTabs() })
		ui.Row().Style(s.Width(64), s.Height(tapTarget), s.Align(s.Center), s.Justify(s.End)).Children(func() {
			ui.DynamicOn(func() bool {
				a.rev.Get()
				return a.state.Entry != nil && a.state.Entry.Editing()
			}, func(editing bool) {
				if editing {
					a.bareIcon("刪除這筆交易", deleteIcon, 22, a.color(func(r roles) s.Color { return r.Danger }), func() {
						if e := a.state.Entry; e != nil {
							e.AskingDelete = true
							a.bump()
						}
					})
					return
				}
				a.bareIcon("類別和標籤", gridIcon, 24, nil, a.openCategories)
			})
		})
	})
}

func (a *app) kindTabs() {
	var segs []segment
	for _, k := range entryKinds {
		segs = append(segs, segment{
			key: string(k), label: kindNames[k],
			on: func() bool {
				a.rev.Get()
				return a.state.Entry != nil && a.state.Entry.Kind == k
			},
			off: func() bool {
				a.rev.Get()
				return a.state.Entry == nil || !slices.Contains(a.state.Entry.Kinds(), k)
			},
			pick: func() {
				if e := a.state.Entry; e != nil {
					a.kindPager.push(string(k), direction(slices.Index(entryKinds, e.Kind), slices.Index(entryKinds, k)))
					e.ChooseKind(k)
					a.bump()
				}
			},
		})
	}
	a.segmented("交易種類", func() float32 { return 72 }, segs)
}

func (a *app) deleteDialog() {
	ui.Watch(a.deletingEntry.Get, func(open, prev bool) {
		if prev && !open && a.state.Entry != nil && a.state.Entry.AskingDelete {
			a.state.Entry.AskingDelete = false
			a.bump()
		}
	})
	a.confirmDialog(a.deletingEntry, "刪除這筆交易？", "", "取消", "刪除", func() {
		if a.state.Entry != nil {
			a.state.Entry.AskingDelete = false
		}
		a.bump()
	}, func() {
		if a.state.Entry != nil {
			a.state.Entry.AskingDelete = false
		}
		a.platform.Haptic(HapticWarning)
		a.deleteEntry()
	})
}

func (a *app) entryMessages() {
	ui.Dynamic(func() {
		a.rev.Get()
		if a.state.Entry != nil && a.state.Entry.Error != "" {
			ui.Text("沒有存成："+a.state.Entry.Error).Style(s.FontSize(13), s.TextColor(s.Palette.Danger), s.TextAlign(s.Center), s.Width(s.Fill), s.Padding(0, pageX, 4))
		}
	})
}

type gridCell struct {
	key, label, text string
	icon             *ui.SVG
	on, other, muted bool
	pickable         bool
	act              func()
}

func (a *app) cell(c gridCell) {
	color := a.color(func(r roles) s.Color {
		switch {
		case c.on:
			return r.Accent
		case c.muted || c.other:
			return r.TextMuted
		}
		return r.Text
	})
	el := ui.Column().Key(c.key).Style(s.Height(76), s.MinWidth(0), s.Justify(s.Center), s.Align(s.Center), s.Gap(8),
		s.Pressed(s.Opacity(0.6))).Role(ui.RoleButton).Label(c.label).Focusable().OnClick(func() {
		if c.pickable {
			a.platform.Haptic(HapticSelection)
		}
		c.act()
	})
	if c.pickable {
		el.Checked(c.on)
	}
	el.Children(func() {
		ui.Icon(c.icon).Style(s.FontSize(28), s.TextColor(color))
		attrs := []s.Attr{s.FontSize(13), s.SingleLine(true), s.TextColor(color)}
		if c.on {
			attrs = append(attrs, s.FontWeight(s.Semibold))
		}
		ui.Text(c.text).Style(attrs...)
	})
}

func gridOf4(key string, body func()) {
	ui.Box().Key(key).Style(s.Columns(s.Repeat(4, s.Fr(1))), s.AutoRows(s.Tracks(s.Fixed(76))), s.Gap(4), s.Width(s.Fill), s.Padding(0, 12), s.NoShrink(true)).Children(body)
}

func (a *app) subcategoryGrid(e *screen.Entry) {
	subs := e.Subcategories()
	ui.Column().Key("grid-wrap").Style(s.Width(s.Fill), s.Padding(8, 0, 0)).Children(func() {
		gridOf4("grid", func() {
			a.cell(gridCell{key: "add", label: "新增子類別", text: "新增", icon: addIcon, muted: true, act: func() {
				a.state.EntryAddSubcategory()
				a.bump()
			}})
			for _, sub := range subs {
				a.cell(gridCell{key: sub.ID, label: sub.Name, text: sub.Name, icon: categoryIcon(e.SubcategoryIcon(sub.ID)), on: sub.ID == e.SubcategoryID, pickable: true, act: func() {
					e.ChooseSubcategory(sub.ID)
					a.bump()
				}})
			}
			if len(subs) == 0 {
				ui.Text("還沒有子類別").Style(s.ColumnSpan(3), s.AlignSelf(s.Center), s.FontSize(15), s.TextColor(s.Palette.TextMuted))
			}
		})
	})
}

func accountIcon(k rules.AccountKind) *ui.SVG {
	switch k {
	case rules.AccountCash:
		return walletIcon
	case rules.AccountICCard:
		return cardIcon
	case rules.AccountInvestment:
		return stockIcon
	}
	return bankIcon
}

func (a *app) transferCells(e *screen.Entry) {
	accounts := e.PayAccounts()
	cells := func(key string, chosen, other string, pick func(id string)) {
		gridOf4(key, func() {
			for _, acc := range accounts {
				a.cell(gridCell{key: acc.ID, label: acc.Name, text: acc.Name, icon: accountIcon(acc.Kind), on: acc.ID == chosen, other: acc.ID == other, pickable: true, act: func() {
					pick(acc.ID)
					a.bump()
				}})
			}
		})
	}
	ui.Column().Key("transfer").Style(s.Width(s.Fill), s.Padding(4, 0, 0)).Children(func() {
		ui.Row().Style(s.Height(32), s.Padding(0, 16), s.Align(s.Center)).Children(func() { sectionTitle("轉出") })
		cells("from", e.AccountID, e.ToAccountID, e.ChooseAccount)
		ui.Row().Style(s.Width(s.Fill), s.Height(40), s.Margin(8, 0, 0), s.Padding(0, 4, 0, 16), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			sectionTitle("轉入")
			a.bareIcon("對調轉出和轉入", transferIcon, 20, a.color(accent), func() {
				from, to := e.AccountID, e.ToAccountID
				e.ChooseAccount(to)
				e.ChooseToAccount(from)
				a.bump()
			})
		})
		cells("to", e.ToAccountID, e.AccountID, e.ChooseToAccount)
	})
}

func label(text string) ui.Element {
	return ui.Text(text).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
}

func (a *app) chips(title string, choices []screen.Choice, chosen func(id string) bool, choose func(id string), extra func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		label(title)
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8)).Children(func() {
			for _, choice := range choices {
				a.chip(choice.ID, choice.Name, func() bool { return chosen(choice.ID) }, true, func() { choose(choice.ID) })
			}
			if extra != nil {
				extra()
			}
		})
	})
}
