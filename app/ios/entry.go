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

func wantedItems(e *screen.Entry) screen.ItemsKey {
	if key, ok := e.ItemsWanted(); ok {
		return key
	}
	return screen.ItemsKey{}
}

func (a *app) entryView(e *screen.Entry) {
	a.entry.kindPager = newPager(string(e.Kind.Peek()))
	ui.Watch(e.Kind.Get, func(k, _ rules.Kind) {
		if k != "" && string(k) != a.entry.kindPager.current.Peek() {
			a.entry.kindPager.jump(string(k))
		}
	})
	ui.Watch(func() screen.ItemsKey { return wantedItems(e) }, func(key, _ screen.ItemsKey) {
		if key.SubcategoryID != "" {
			a.readItems(key)
		}
	})
	ui.Watch(func() rules.RateDay {
		if currency, date, ok := e.RateWanted(); ok {
			return rules.RateDay{Currency: currency, Date: date}
		}
		return rules.RateDay{}
	}, func(rd, _ rules.RateDay) {
		if rd.Currency != "" {
			a.readRate(rd.Currency, rd.Date)
		}
	})
	ui.Column().Key("entry").Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Children(func() {
		a.entryBar(e)
		a.entryMessages(e)
		ui.Box().Key("kind-pages").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Position(s.Relative)).Children(func() {
			for _, k := range entryKinds {
				key := string(k)
				a.entry.kindPager.page(key, nil, func() {
					ui.Box().Key("upper").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
						ui.ScrollView().Scrollbars(false).Key("grid-scroll").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
							if k == rules.KindTransfer {
								a.transferCells(e)
							} else {
								a.subcategoryGrid(e, k)
							}
							ui.Column().Key("under-form").Style(s.Width(s.Fill), s.Height(formSpace), s.NoShrink(true))
						})
					})
					a.entryForm(e, k)
					a.entryPad(e)
				})
			}
		})
	})
	a.deleteDialog(e)
	a.entrySheets(e)
	a.currencyDialog(e)
	a.dateDialog(e)
	a.categoriesOverEntry()
	a.subcategoryPage()
}

func (a *app) entryBar(e *screen.Entry) {
	sending := func() bool { return entrySending(e) }
	ui.Row().Key("entry-bar").Style(s.Width(s.Fill), s.Height(topBarHeight), s.Align(s.Center), s.Padding(0, 4), s.NoShrink(true)).Children(func() {
		ui.Row().Style(s.Width(64), s.Height(tapTarget), s.Align(s.Center)).Children(func() {
			a.bareIcon("關閉", closeIcon, 24, nil, a.state.CloseEntry).Disabled(sending)
		})
		ui.Row().Style(s.Grow(1), s.Basis(0), s.Justify(s.Center)).Children(func() { a.kindTabs(e) })
		ui.Row().Style(s.Width(64), s.Height(tapTarget), s.Align(s.Center), s.Justify(s.End)).Children(func() {
			if e.Editing() {
				a.bareIcon("刪除這筆交易", deleteIcon, 22, a.color(func(r roles) s.Color { return r.Danger }), func() {
					e.AskingDelete.Set(true)
				}).Disabled(sending)
				return
			}
			a.bareIcon("類別和標籤", gridIcon, 24, nil, a.openCategories).Disabled(sending)
		})
	})
}

func (a *app) kindTabs(e *screen.Entry) {
	sending := func() bool { return entrySending(e) }
	var segs []segment
	for _, k := range entryKinds {
		segs = append(segs, segment{
			key: string(k), label: kindNames[k],
			on:  func() bool { return e.Kind.Get() == k },
			off: func() bool { return sending() || !slices.Contains(e.Kinds(), k) },
			pick: func() {
				a.entry.kindPager.push(string(k), direction(slices.Index(entryKinds, e.Kind.Peek()), slices.Index(entryKinds, k)))
				e.ChooseKind(k)
			},
		})
	}
	a.segmented("交易種類", func() float32 { return 72 }, segs)
}

func (a *app) deleteDialog(e *screen.Entry) {
	a.confirmDialog(e.AskingDelete, "刪除這筆交易？", "", "取消", "刪除", func() {
		e.AskingDelete.Set(false)
	}, func() {
		e.AskingDelete.Set(false)
		a.platform.Haptic(HapticWarning)
		a.deleteEntry()
	})
}

func (a *app) entryMessages(e *screen.Entry) {
	ui.Row().Key("entry-messages").Style(s.Width(s.Fill), s.Height(24), s.Justify(s.Center), s.Align(s.Center), s.Padding(0, pageX), s.NoShrink(true)).Children(func() {
		ui.DynamicOn(e.Change.Get, func(c screen.FormChange) {
			switch c.State {
			case screen.ChangeSending:
				ui.Row().Key("entry-sending").Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Spinner().Label("送出中").Style(s.FontSize(13))
					ui.Text("送出中").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				})
			case screen.ChangeFailed:
				if c.Error != "" {
					ui.Text("沒有存成："+c.Error).Style(s.FontSize(13), s.TextColor(s.Palette.Danger), s.TextAlign(s.Center))
				}
			}
		})
	})
}

type gridCell struct {
	key, label, text string
	labelFn, textFn  func() string
	icon             *ui.SVG
	iconFn           func() *ui.SVG
	on, other, off   func() bool
	muted            bool
	pickable         bool
	act              func()
}

func (a *app) cell(c gridCell) {
	isOn := func() bool { return c.on != nil && c.on() }
	isOther := func() bool { return c.other != nil && c.other() }
	isOff := func() bool { return c.off != nil && c.off() }
	color := a.color(func(r roles) s.Color {
		switch {
		case isOff() || c.muted || isOther():
			return r.TextMuted
		case isOn():
			return r.Accent
		}
		return r.Text
	})
	el := ui.Column().Key(c.key).Style(s.Height(76), s.MinWidth(0), s.Justify(s.Center), s.Align(s.Center), s.Gap(8),
		s.Pressed(s.Opacity(0.6))).Role(ui.RoleButton).Disabled(isOff).Focusable().OnClick(func() {
		if ui.Untrack(isOff) {
			return
		}
		if c.pickable {
			a.platform.Haptic(HapticSelection)
		}
		c.act()
	})
	if c.labelFn != nil {
		el.Label(c.labelFn)
	} else {
		el.Label(c.label)
	}
	if c.pickable {
		el.Checked(isOn)
	}
	el.Children(func() {
		if c.iconFn != nil {
			ui.Icon(c.iconFn).Style(s.FontSize(28), s.TextColor(color))
		} else {
			ui.Icon(c.icon).Style(s.FontSize(28), s.TextColor(color))
		}
		attrs := []s.Attr{s.FontSize(13), s.SingleLine(true), s.TextColor(color), s.Dynamic(func() s.Attr {
			if isOn() {
				return s.FontWeight(s.Semibold)
			}
			return s.Attr{}
		})}
		if c.textFn != nil {
			ui.Text(c.textFn).Style(attrs...)
		} else {
			ui.Text(c.text).Style(attrs...)
		}
	})
}

func gridOf4(key string, body func()) {
	ui.Box().Key(key).Style(s.Columns(s.Repeat(4, s.Fr(1))), s.AutoRows(s.Tracks(s.Fixed(76))), s.Gap(4), s.Width(s.Fill), s.Padding(0, 12), s.NoShrink(true)).Children(body)
}

func (a *app) subcategoryGrid(e *screen.Entry, kind rules.Kind) {
	sending := func() bool { return entrySending(e) }
	sel := ui.NewSelector(e.SubcategoryID)
	subs := func() []screen.Choice { return e.SubcategoriesFor(kind) }
	ui.Column().Key("grid-wrap").Style(s.Width(s.Fill), s.Padding(8, 0, 0)).Children(func() {
		gridOf4("grid", func() {
			a.cell(gridCell{key: "add", label: "新增子類別", text: "新增", icon: addIcon, muted: true, off: sending, act: a.state.EntryAddSubcategory})
			ui.ForStore(subs, func(sub screen.Choice) string { return sub.ID }, func(st *ui.Store[screen.Choice]) {
				id := st.Peek().ID
				name := st.Select(func(c *screen.Choice) string { return c.Name })
				a.cell(gridCell{
					key: id, labelFn: name.Get, textFn: name.Get,
					iconFn:   func() *ui.SVG { return categoryIcon(e.SubcategoryIcon(id)) },
					on:       func() bool { return sel.Is(id) },
					off:      sending,
					pickable: true,
					act: func() {
						same := e.SubcategoryID.Peek() == id
						e.ChooseSubcategory(id)
						if same {
							if key := ui.Untrack(func() screen.ItemsKey { return wantedItems(e) }); key.SubcategoryID != "" {
								a.readItems(key)
							}
						}
					},
				})
			})
			ui.Show(func() bool { return len(subs()) == 0 }, func() {
				ui.Text("還沒有子類別").Style(s.ColumnSpan(3), s.AlignSelf(s.Center), s.FontSize(15), s.TextColor(s.Palette.TextMuted))
			})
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
	sending := func() bool { return entrySending(e) }
	fromSel := ui.NewSelector(e.AccountID)
	toSel := ui.NewSelector(e.ToAccountID)
	cells := func(key string, chosen, other *ui.Selector[string], pick func(id string)) {
		gridOf4(key, func() {
			ui.ForStore(e.PayAccounts, func(acc screen.AccountChoice) string { return acc.ID }, func(st *ui.Store[screen.AccountChoice]) {
				id := st.Peek().ID
				name := st.Select(func(acc *screen.AccountChoice) string { return acc.Name })
				kind := st.Select(func(acc *screen.AccountChoice) rules.AccountKind { return acc.Kind })
				a.cell(gridCell{
					key: key + "-" + id, labelFn: name.Get, textFn: name.Get,
					iconFn:   func() *ui.SVG { return accountIcon(kind.Get()) },
					on:       func() bool { return chosen.Is(id) },
					other:    func() bool { return other.Is(id) },
					off:      sending,
					pickable: true,
					act:      func() { pick(id) },
				})
			})
		})
	}
	ui.Column().Key("transfer-accounts").Style(s.Width(s.Fill), s.Padding(4, 0, 0)).Children(func() {
		ui.Row().Style(s.Height(32), s.Padding(0, 16), s.Align(s.Center)).Children(func() { sectionTitle("轉出") })
		cells("from", fromSel, toSel, e.ChooseAccount)
		ui.Row().Style(s.Width(s.Fill), s.Height(40), s.Margin(8, 0, 0), s.Padding(0, 4, 0, 16), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			sectionTitle("轉入")
			a.bareIcon("對調轉出和轉入", transferIcon, 20, a.color(accent), func() {
				from, to := e.AccountID.Peek(), e.ToAccountID.Peek()
				e.ChooseAccount(to)
				e.ChooseToAccount(from)
			}).Disabled(sending)
		})
		cells("to", toSel, fromSel, e.ChooseToAccount)
	})
}
