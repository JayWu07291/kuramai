package main

import (
	"slices"
	"strings"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type entrySheet int

const (
	sheetNone entrySheet = iota
	sheetPayment
	sheetMerchant
	sheetTags
	sheetNote
	sheetItems
	sheetItemText
)

func (sh entrySheet) typing() bool { return sh == sheetNote || sh == sheetItemText }

func (a *app) openSheet(e *screen.Entry, sh entrySheet) {
	if e.Change.Peek().State == screen.ChangeSending {
		return
	}
	a.initSignals()
	e.Keypad.Set(false)
	a.entry.newName.Set("")
	a.entry.sheet.Set(sh)
}

func (a *app) closeSheet() {
	a.initSignals()
	a.entry.sheet.Set(sheetNone)
	if !a.state.ChangeSending() {
		a.state.CloseCategoryForms()
	}
}

func (a *app) entrySheets(e *screen.Entry) {
	ui.DynamicOn(a.entry.sheet.Get, func(sh entrySheet) {
		switch sh {
		case sheetPayment:
			a.paymentPage(e)
		case sheetMerchant:
			a.merchantPage(e)
		case sheetItems:
			a.itemsPage(e)
		case sheetTags:
			a.tagSheet(e)
		case sheetNote, sheetItemText:
			a.typingPanel(e, sh)
		}
	})
	a.newTagDialog(e)
}

func (a *app) pageList(body func()) {
	ui.ScrollView().Scrollbars(false).Key("list").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(bottomPad(0, 16))).Children(body)
	})
}

func (a *app) paymentPage(e *screen.Entry) {
	acctSel := ui.NewSelector(e.AccountID)
	methodSel := ui.NewSelector(e.Method)
	a.pushPage("payment", payLabel(e.Kind.Peek()), a.closeSheet, nil, func() {
		a.pageList(func() {
			ui.Row().Style(s.Height(8))
			cardTitle("帳戶")
			a.card("accounts", func() {
				ui.ForStore(e.PayAccounts, func(acc screen.AccountChoice) string { return acc.ID }, func(st *ui.Store[screen.AccountChoice]) {
					id := st.Peek().ID
					name := st.Select(func(acc *screen.AccountChoice) string { return acc.Name })
					kind := st.Select(func(acc *screen.AccountChoice) rules.AccountKind { return acc.Kind })
					value := st.Select(func(acc *screen.AccountChoice) string {
						if acc.Currency != rules.HomeCurrency {
							return acc.Currency
						}
						return ""
					})
					a.listRow(listItem{
						key: id, titleFn: name.Get, valueFn: value.Get,
						iconFn: func() *ui.SVG { return accountIcon(kind.Get()) },
						height: formRow, lineFn: lineUnlessLast(e.PayAccounts, func(acc screen.AccountChoice) string { return acc.ID }, id, iconLine),
						checked: func() bool { return acctSel.Is(id) },
						open: func() {
							a.platform.Haptic(HapticSelection)
							e.ChooseAccount(id)
							if !e.NeedsMethod() {
								a.closeSheet()
							}
						},
					})
				})
			})
			ui.Show(e.NeedsMethod, func() {
				ui.Row().Style(s.Height(8))
				cardTitle("付款方式")
				a.card("methods", func() {
					ui.ForStore(e.Methods, func(m rules.PaymentMethod) rules.PaymentMethod { return m }, func(st *ui.Store[rules.PaymentMethod]) {
						m := st.Peek()
						a.listRow(listItem{
							key: string(m), title: m.Label(), height: formRow,
							lineFn:  lineUnlessLast(e.Methods, func(x rules.PaymentMethod) rules.PaymentMethod { return x }, m, textLine),
							checked: func() bool { return methodSel.Is(m) },
							open: func() {
								a.platform.Haptic(HapticSelection)
								e.ChooseMethod(m)
								a.closeSheet()
							},
						})
					})
				})
			})
		})
	})
}

func (a *app) plainRow(it listItem) ui.Element {
	it.height = 60
	return a.fillRow(ui.Row().Key(it.key+"-row"), it).Style(s.Background(s.Transparent), s.Padding(0, pageX), s.Pressed(s.Opacity(0.6)))
}

type merchantRowKind int

const (
	merchantRow merchantRowKind = iota
	merchantRowNone
	merchantRowNew
	merchantRowError
)

type merchantListItem struct {
	key, id, newName, title string
	kind                    merchantRowKind
}

func listBottomPad() func() s.Edges {
	safe := ui.Current().SafeArea()
	return func() s.Edges { return s.Pad(0, 0, max(safe.Get().Bottom, 16)+16, 0) }
}

func searchListPage[T any, K comparable](a *app, key, title, placeholder string, query *ui.Signal[string], above func(), items func() []T, itemKey func(T) K, rowLabel func(T) string, row func(T, ui.ListRow)) {
	a.pushPage(key, title, a.closeSheet, nil, func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(4, pageX, 8), s.NoShrink(true)).Children(func() {
			a.searchField(query, placeholder)
		})
		if above != nil {
			above()
		}
		ui.Box().Key("list").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			ui.List(items, itemKey, row).RowHeight(60).RowLabel(rowLabel).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(listBottomPad()))
		})
	})
}

func (a *app) merchantPage(e *screen.Entry) {
	query := ui.NewSignal("")
	items := func() []merchantListItem {
		q := strings.TrimSpace(query.Get())
		merchants := e.Merchants()
		var out []merchantListItem
		if q == "" && e.MerchantID.Get() != "" {
			out = append(out, merchantListItem{key: "none", title: "不填店家", kind: merchantRowNone})
		}
		if q != "" && !slices.ContainsFunc(merchants, func(m screen.Choice) bool { return m.Name == q }) {
			out = append(out, merchantListItem{key: "new-" + q, newName: q, title: "新增「" + q + "」", kind: merchantRowNew})
		}
		if f := a.state.CategoriesState.MerchantForm.Get(); f != nil && f.Change.Get().State == screen.ChangeFailed {
			out = append(out, merchantListItem{key: "err", title: "沒有新增：" + f.Change.Get().Error, kind: merchantRowError})
		}
		for _, m := range merchants {
			if q != "" && !strings.Contains(strings.ToLower(m.Name), strings.ToLower(q)) {
				continue
			}
			out = append(out, merchantListItem{key: m.ID, id: m.ID, title: m.Name, kind: merchantRow})
		}
		return out
	}
	searchListPage(a, "merchants", "店家", "搜尋或新增店家", query, nil, items,
		func(it merchantListItem) string { return it.key },
		func(it merchantListItem) string { return it.title },
		func(it merchantListItem, _ ui.ListRow) {
			switch it.kind {
			case merchantRowNone:
				a.plainRow(listItem{key: it.key, title: it.title, icon: closeIcon, open: func() {
					e.ChooseMerchant("")
					a.closeSheet()
				}})
			case merchantRowNew:
				a.plainRow(listItem{key: it.key, title: it.title, icon: addIcon, iconColor: a.color(accent), titleColor: a.color(accent), open: func() {
					a.entry.newName.Set(it.newName)
					a.addMerchant()
					if a.state.CategoriesState.MerchantForm.Peek() == nil {
						a.closeSheet()
					}
				}})
			case merchantRowError:
				ui.Row().Key(it.key+"-row").Style(s.Width(s.Fill), s.Height(60), s.Padding(0, pageX), s.Align(s.Center)).Children(func() {
					ui.Text(it.title).Style(s.FontSize(13), s.TextColor(s.Palette.Danger))
				})
			default:
				a.plainRow(listItem{
					key: it.key, title: it.title, icon: storeIcon,
					detailFn:  func() string { return e.MerchantNote(it.id) },
					iconColor: a.color(func(r roles) s.Color { return r.Text }),
					checked:   func() bool { return it.id == e.MerchantID.Get() },
					open: func() {
						e.ChooseMerchant(it.id)
						a.closeSheet()
					},
				}).Label("選 " + it.title)
			}
		})
}

func (a *app) itemsPage(e *screen.Entry) {
	title := ui.Untrack(e.SubcategoryName) + "的品項"
	if e.Kind.Peek() == rules.KindTransfer {
		title = "轉帳的品項"
	}
	query := ui.NewSignal("")
	items := func() []screen.ItemRow { return e.SearchItems(strings.TrimSpace(query.Get())) }
	above := func() {
		ui.Show(func() bool { return len(e.FrequentItems()) == 0 }, func() {
			a.emptyState(emptyRow, listIcon, "這個子類別還沒有用過的品項", "", nil)
		})
		ui.Show(func() bool { return len(e.FrequentItems()) > 0 && len(items()) == 0 }, func() {
			ui.DynamicOn(func() string { return strings.TrimSpace(query.Get()) }, func(q string) {
				a.emptyState(emptyRow, searchIcon, "沒有符合「"+q+"」的品項", "", nil)
			})
		})
	}
	searchListPage(a, "items", title, "搜尋品項", query, above, items,
		func(r screen.ItemRow) string { return r.Item },
		func(r screen.ItemRow) string { return r.Label },
		func(r screen.ItemRow, _ ui.ListRow) {
			a.plainRow(listItem{
				key: r.Item, title: r.Label, detail: r.Detail, icon: listIcon,
				checked: func() bool { return r.Item == e.Item.Get() },
				open: func() {
					e.ChooseItem(r.Item)
					a.closeSheet()
				},
			}).Label("選 " + r.Label)
		})
}

func (a *app) tagSheet(e *screen.Entry) {
	a.bottomSheet("標籤", a.closeSheet, func() {
		ui.Row().Key("tags").Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.MinHeight(120), s.Align(s.Start)).Children(func() {
			ui.ForStore(e.Tags, func(t screen.Choice) string { return t.ID }, func(st *ui.Store[screen.Choice]) {
				id := st.Peek().ID
				name := st.Select(func(c *screen.Choice) string { return c.Name })
				a.chipOf(id, name.Get, name.Get, func() bool { return slices.Contains(e.TagIDs.Get(), id) }, true, func() {
					a.platform.Haptic(HapticSelection)
					e.ToggleTag(id)
				})
			})
			ui.Row().Key("new-tag").Style(s.Height(tapTarget), s.Padding(0, 12), s.Gap(8), s.Align(s.Center)).
				Role(ui.RoleButton).Label("新增標籤").Focusable().OnClick(func() {
				a.entry.newName.Set("")
				a.entry.newTagOpen.Set(true)
			}).Children(func() {
				ui.Icon(addIcon).Style(s.FontSize(16), s.TextColor(s.Palette.Accent))
				ui.Text("新增標籤").Style(s.FontSize(15), s.TextColor(s.Palette.Accent))
			})
		})
	})
}

func (a *app) newTagDialog(e *screen.Entry) {
	problem := func() string {
		name := strings.TrimSpace(a.entry.newName.Get())
		if name != "" && slices.ContainsFunc(e.Tags(), func(t screen.Choice) bool { return t.Name == name }) {
			return "已有這個標籤"
		}
		if f := a.state.CategoriesState.TagForm.Get(); f != nil && f.Change.Get().State == screen.ChangeFailed {
			return "沒有新增：" + f.Change.Get().Error
		}
		return ""
	}
	a.nameDialog(a.entry.newTagOpen, "新增標籤", "例如：旅行-大阪", a.entry.newName, problem, "新增", func() {
		a.addTag()
		if f := a.state.CategoriesState.TagForm.Peek(); f == nil || f.Change.Peek().State != screen.ChangeFailed {
			a.entry.newTagOpen.Set(false)
			a.entry.newName.Set("")
		}
	})
}

func (a *app) typingPanel(e *screen.Entry, sh entrySheet) {
	safe := ui.Current().SafeArea()
	done := func() {
		if a.entry.sheet.Peek() != sh {
			return
		}
		a.entry.sheet.Set(sheetNone)
		if sh == sheetItemText {
			e.Keypad.Set(true)
		}
	}
	ui.Overlay(func() {
		ui.Column().Key("typing").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0)).Modal().OverlayShortcut(0, ui.KeyEscape, done).Children(func() {
			ui.Column().Key("dim").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Background(s.RGBA(0, 0, 0, 0.2)),
				ui.Animate(enterExit("slide-in", "slide-out", ui.Transition{Opacity: true})), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0))).
				Label("收起鍵盤").OnClick(done)
			panel := ui.Column().Key("typing-panel").Style(s.Position(s.Absolute), s.Left(0), s.Right(0),
				s.Bottom(func() s.Length { return s.Px(safe.Get().Bottom) }),
				s.Padding(12, pageX, 8), s.Gap(4),
				ui.Animate(enterExit("slide-in", "slide-out", ui.Transition{Pose: true})), s.Enter(s.Y(40)), s.Exit(s.Y(40)))
			a.rounded(panel, surface, sheetRadius, sheetRadius, 0, 0).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Height(formRow), s.Align(s.Center), s.Gap(8)).Children(func() {
					if sh == sheetItemText {
						ui.Icon(func() *ui.SVG { return categoryIcon(e.SubcategoryIcon(e.SubcategoryID.Get())) }).Style(s.FontSize(24), s.TextColor(s.Palette.Accent), s.NoShrink(true))
						placeholder := ui.Untrack(e.SubcategoryName)
						if placeholder == "" || e.Kind.Peek() == rules.KindTransfer {
							placeholder = "品項"
						}
						a.field(e.Item, fieldSpec{label: "品項", placeholder: placeholder, panel: true, grow: true, ring: true}).
							OnChange(e.SyncTypedItem).ReturnKey(ui.ReturnDone).OnSubmit(done).AutoFocus()
					} else {
						ui.Icon(noteIcon).Style(s.FontSize(22), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						a.field(e.Note, fieldSpec{label: "備註", placeholder: "備註", panel: true, grow: true, ring: true}).
							ReturnKey(ui.ReturnDone).OnSubmit(done).AutoFocus()
					}
					ui.Row().Key("done").Style(s.Height(tapTarget), s.Padding(0, 4), s.Align(s.Center), s.NoShrink(true)).
						Role(ui.RoleButton).Label("完成").Focusable().OnPress(func(down bool) {
						if down {
							done()
						}
					}).OnClick(done).Children(func() {
						ui.Text("完成").Style(s.FontSize(17), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
					})
				})
				if sh != sheetItemText {
					return
				}
				suggestions := func() []screen.ItemRow {
					rows := e.SearchItems(strings.TrimSpace(e.Item.Get()))
					return rows[:min(len(rows), 6)]
				}
				ui.ScrollView().Scrollbars(false).Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill), s.Height(tapTarget)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.ForStore(suggestions, func(r screen.ItemRow) string { return r.Item }, func(st *ui.Store[screen.ItemRow]) {
							itemKey := st.Peek().Item
							label := st.Select(func(r *screen.ItemRow) string { return r.Label })
							a.chipOf(itemKey, label.Get, func() string { return "常用品項：" + label.Get() }, func() bool { return false }, true, func() {
								e.ChooseItem(itemKey)
								done()
							})
						})
					})
				})
			})
		})
	})
}

func (a *app) openCurrencyWheel(e *screen.Entry) {
	if e.Change.Peek().State == screen.ChangeSending {
		return
	}
	a.initSignals()
	currencies := e.Currencies()
	if len(currencies) == 0 {
		return
	}
	cur := e.Amount.Currency.Peek()
	i := max(slices.IndexFunc(currencies, func(c screen.Choice) bool { return c.ID == cur }), 0)
	a.entry.wheelIndex.Set(i)
	a.entry.currencyOpen.Set(true)
}

func (a *app) currencyDialog(e *screen.Entry) {
	a.currencyWheel(a.entry.currencyOpen, a.entry.wheelIndex, e.Currencies, e.ChooseCurrency)
}

func (a *app) currencyWheel(open *ui.Signal[bool], index *ui.Signal[int], list func() []screen.Choice, pick func(id string)) {
	ui.Dialog(open, func(panel ui.Element) {
		currencies := ui.Untrack(list)
		if len(currencies) == 0 {
			return
		}
		a.dialogPanel(panel, dialogWidth)
		dialogTitle("幣別")
		ui.Column().Style(s.Width(s.Fill)).Children(func() { a.wheelList(index, currencies) })
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			a.pill("取消", false, false, nil, func() { open.Set(false) })
			a.pill("確定", true, false, nil, func() {
				pick(currencies[min(max(index.Peek(), 0), len(currencies)-1)].ID)
				open.Set(false)
			}).Label("選這個幣別")
		})
	})
}

func (a *app) openDatePicker(e *screen.Entry) {
	if e.Change.Peek().State == screen.ChangeSending {
		return
	}
	a.initSignals()
	d := e.Date.Peek()
	a.entry.dateMonth.Set(d[:min(len(d), 7)])
	a.entry.dateOpen.Set(true)
}

const datePickerWidth = 7*44 + 2*16

func (a *app) dateDialog(e *screen.Entry) {
	ui.Dialog(a.entry.dateOpen, func(panel ui.Element) {
		a.dialogPanel(panel, datePickerWidth)
		a.monthPanel(a.entry.dateMonth, e.Date.Get, func(date string) {
			e.ChooseDate(date)
			a.entry.dateOpen.Set(false)
		})
	})
}

func (a *app) monthPanel(month *ui.Signal[string], picked func() string, pick func(date string)) {
	choose := func(date string) {
		a.platform.Haptic(HapticSelection)
		pick(date)
	}
	ui.DynamicOn(month.Get, func(m string) {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text(screen.MonthLabel(m)).Style(s.Grow(1), s.FontSize(17), s.FontWeight(s.Semibold), s.Padding(0, 0, 0, 8))
			ui.Row().Key("today").Style(s.Height(tapTarget), s.Padding(0, 8), s.Align(s.Center)).Role(ui.RoleButton).Label("今日").Focusable().OnClick(func() {
				choose(ui.Untrack(a.state.Today))
			}).Children(func() {
				ui.Text("今日").Style(s.FontSize(17), s.TextColor(s.Palette.Accent))
			})
			a.bareIcon("上個月", previousIcon, 20, nil, func() { month.Set(screen.ShiftMonth(m, -1)) })
			a.bareIcon("下個月", nextIcon, 20, nil, func() { month.Set(screen.ShiftMonth(m, 1)) })
		})
		a.monthGrid(m, picked, a.state.Today, choose)
	})
}
