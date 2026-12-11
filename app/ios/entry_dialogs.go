package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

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
	a.initSignals()
	e.Keypad = false
	a.newName.Set("")
	a.sheet = sh
	a.sheetSig.Set(sh)
	a.bump()
}

func (a *app) closeSheet() {
	a.initSignals()
	a.sheet = sheetNone
	a.sheetSig.Set(sheetNone)
	if !a.state.ChangeSending() {
		a.state.CloseCategoryForms()
	}
	a.bump()
}

func (a *app) entrySheets() {
	ui.DynamicOn(a.sheetSig.Get, func(sh entrySheet) {
		if a.state.Entry == nil {
			return
		}
		switch sh {
		case sheetPayment:
			a.paymentPage()
		case sheetMerchant:
			a.merchantPage()
		case sheetItems:
			a.itemsPage()
		case sheetTags:
			a.tagSheet()
		case sheetNote, sheetItemText:
			a.typingPanel(sh)
		}
	})
	a.newTagDialog()
}

func (a *app) pageList(body func()) {
	ui.ScrollView().Key("list").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(bottomPad(0, 16))).Children(body)
	})
}

func (a *app) paymentPage() {
	a.pushPage("payment", payLabel(a.state.Entry.Kind), a.closeSheet, nil, func() {
		a.pageList(func() {
			ui.Dynamic(func() {
				a.rev.Get()
				e := a.state.Entry
				if e == nil {
					return
				}
				ui.Row().Style(s.Height(8))
				cardTitle("帳戶")
				accounts := e.PayAccounts()
				a.card("accounts", func() {
					for i, acc := range accounts {
						value := ""
						if acc.Currency != rules.HomeCurrency {
							value = acc.Currency
						}
						line := float32(0)
						if i < len(accounts)-1 {
							line = iconLine
						}
						a.listRow(listItem{key: acc.ID, title: acc.Name, value: value, icon: accountIcon(acc.Kind), height: formRow, line: line,
							checked: func() bool { return acc.ID == e.AccountID }, open: func() {
								a.platform.Haptic(HapticSelection)
								e.ChooseAccount(acc.ID)
								if !e.NeedsMethod() {
									a.closeSheet()
									return
								}
								a.bump()
							}})
					}
				})
				if !e.NeedsMethod() {
					return
				}
				ui.Row().Style(s.Height(8))
				cardTitle("付款方式")
				methods := e.Methods()
				a.card("methods", func() {
					for i, m := range methods {
						line := float32(0)
						if i < len(methods)-1 {
							line = textLine
						}
						a.listRow(listItem{key: string(m), title: m.Label(), height: formRow, line: line,
							checked: func() bool { return m == e.Method }, open: func() {
								a.platform.Haptic(HapticSelection)
								e.ChooseMethod(m)
								a.closeSheet()
							}})
					}
				})
			})
		})
	})
}

func (a *app) searchPage(key, title, placeholder string, rows func(query string)) {
	query := ui.NewSignal("")
	a.pushPage(key, title, a.closeSheet, nil, func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(4, pageX, 8), s.NoShrink(true)).Children(func() {
			a.searchField(query, placeholder)
		})
		ui.ScrollView().Key("list").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(bottomPad(0, 16))).Children(func() {
				ui.Dynamic(func() {
					a.rev.Get()
					if a.state.Entry != nil {
						rows(strings.TrimSpace(query.Get()))
					}
				})
			})
		})
	})
}

func (a *app) plainRow(it listItem) ui.Element {
	it.height = 60
	return a.fillRow(ui.Row().Key(it.key), it).Style(s.Background(s.Transparent), s.Padding(0, 0), s.Pressed(s.Opacity(0.6)))
}

func (a *app) merchantPage() {
	a.searchPage("merchants", "店家", "搜尋或新增店家", func(q string) {
		e := a.state.Entry
		merchants := e.Merchants()
		if q == "" && e.MerchantID != "" {
			a.plainRow(listItem{key: "none", title: "不填店家", icon: closeIcon, open: func() {
				e.ChooseMerchant("")
				a.closeSheet()
			}})
		}
		if q != "" && !slices.ContainsFunc(merchants, func(m screen.Choice) bool { return m.Name == q }) {
			a.plainRow(listItem{key: "new", title: "新增「" + q + "」", icon: addIcon, iconColor: a.color(accent), titleColor: a.color(accent), open: func() {
				a.newName.Set(q)
				a.addMerchant()
				if a.state.MerchantForm == nil {
					a.closeSheet()
				}
			}})
		}
		if f := a.state.MerchantForm; f != nil && f.Change.State == screen.ChangeFailed {
			ui.Text("沒有新增："+f.Change.Error).Style(s.FontSize(13), s.TextColor(s.Palette.Danger), s.Padding(4, 0))
		}
		for _, m := range merchants {
			if q != "" && !strings.Contains(strings.ToLower(m.Name), strings.ToLower(q)) {
				continue
			}
			a.plainRow(listItem{key: m.ID, title: m.Name, detail: e.MerchantNote(m.ID), icon: storeIcon, iconColor: a.color(func(r roles) s.Color { return r.Text }),
				checked: func() bool { return m.ID == e.MerchantID }, open: func() {
					e.ChooseMerchant(m.ID)
					a.closeSheet()
				}}).Label("選 " + m.Name)
		}
	})
}

func (a *app) itemsPage() {
	title := a.state.Entry.SubcategoryName() + "的品項"
	if a.state.Entry.Kind == rules.KindTransfer {
		title = "轉帳的品項"
	}
	a.searchPage("items", title, "搜尋品項", func(q string) {
		e := a.state.Entry
		items := e.SearchItems(q)
		switch {
		case len(e.FrequentItems()) == 0:
			a.emptyState(emptyRow, listIcon, "這個子類別還沒有用過的品項", "", nil)
		case len(items) == 0:
			a.emptyState(emptyRow, searchIcon, "沒有符合「"+q+"」的品項", "", nil)
		}
		for _, r := range items {
			a.plainRow(listItem{key: r.Item, title: r.Label, detail: r.Detail, icon: listIcon,
				checked: func() bool { return r.Item == e.Item }, open: func() {
					e.ChooseItem(r.Item)
					a.closeSheet()
				}}).Label("選 " + r.Label)
		}
	})
}

func (a *app) tagSheet() {
	a.bottomSheet("標籤", a.closeSheet, func() {
		ui.Dynamic(func() {
			a.rev.Get()
			e := a.state.Entry
			if e == nil {
				return
			}
			ui.Row().Key("tags").Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.MinHeight(120), s.Align(s.Start)).Children(func() {
				for _, tag := range e.Tags() {
					a.chip(tag.ID, tag.Name, func() bool { return slices.Contains(e.TagIDs, tag.ID) }, true, func() {
						a.platform.Haptic(HapticSelection)
						e.ToggleTag(tag.ID)
						a.bump()
					})
				}
				ui.Row().Key("new-tag").Style(s.Height(tapTarget), s.Padding(0, 12), s.Gap(8), s.Align(s.Center)).
					Role(ui.RoleButton).Label("新增標籤").Focusable().OnClick(func() {
					a.newName.Set("")
					a.newTagOpen.Set(true)
				}).Children(func() {
					ui.Icon(addIcon).Style(s.FontSize(16), s.TextColor(s.Palette.Accent))
					ui.Text("新增標籤").Style(s.FontSize(15), s.TextColor(s.Palette.Accent))
				})
			})
		})
	})
}

func (a *app) newTagDialog() {
	problem := func() string {
		a.rev.Get()
		name := strings.TrimSpace(a.newName.Get())
		if e := a.state.Entry; e != nil && name != "" && slices.ContainsFunc(e.Tags(), func(t screen.Choice) bool { return t.Name == name }) {
			return "已有這個標籤"
		}
		if f := a.state.TagForm; f != nil && f.Change.State == screen.ChangeFailed {
			return "沒有新增：" + f.Change.Error
		}
		return ""
	}
	a.nameDialog(a.newTagOpen, "新增標籤", "例如：旅行-大阪", a.newName, problem, "新增", func() {
		a.addTag()
		if a.state.TagForm == nil {
			a.newTagOpen.Set(false)
			a.newName.Set("")
		}
	})
}

func (a *app) typingPanel(sh entrySheet) {
	safe := ui.Current().SafeArea()
	e := a.state.Entry
	done := func() {
		a.sheet = sheetNone
		a.sheetSig.Set(sheetNone)
		if cur := a.state.Entry; cur != nil && sh == sheetItemText {
			cur.Keypad = true
		}
		a.bump()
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
			a.smoothFill(panel, surface, sheetRadius, sheetRadius, 0, 0).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Height(formRow), s.Align(s.Center), s.Gap(8)).Children(func() {
					if sh == sheetItemText {
						ui.Icon(categoryIcon(e.SubcategoryIcon(e.SubcategoryID))).Style(s.FontSize(24), s.TextColor(s.Palette.Accent), s.NoShrink(true))
						placeholder := e.SubcategoryName()
						if placeholder == "" || e.Kind == rules.KindTransfer {
							placeholder = "品項"
						}
						ui.Watch(a.itemText.Get, func(text, _ string) {
							if cur := a.state.Entry; cur != nil && cur.Item != text {
								cur.TypeItem(text)
								a.bump()
							}
						})
						a.field(a.itemText, "品項", placeholder, nil, true).ReturnKey(ui.ReturnDone).OnSubmit(done).AutoFocus().Style(s.Grow(1), s.Basis(0), s.Width(s.Auto), s.BorderWidth(2), s.BorderColor(s.Palette.Accent))
					} else {
						ui.Icon(noteIcon).Style(s.FontSize(22), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						note := ui.NewSignal(e.Note)
						ui.Watch(note.Get, func(text, _ string) {
							if cur := a.state.Entry; cur != nil && cur.Note != text {
								cur.Note = text
								a.bump()
							}
						})
						a.field(note, "備註", "備註", nil, true).ReturnKey(ui.ReturnDone).OnSubmit(done).AutoFocus().Style(s.Grow(1), s.Basis(0), s.Width(s.Auto), s.BorderWidth(2), s.BorderColor(s.Palette.Accent))
					}
					ui.Row().Key("done").Style(s.Height(tapTarget), s.Padding(0, 4), s.Align(s.Center), s.NoShrink(true)).
						Role(ui.RoleButton).Label("完成").Focusable().OnClick(done).Children(func() {
						ui.Text("完成").Style(s.FontSize(17), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
					})
				})
				if sh != sheetItemText {
					return
				}
				ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill), s.Height(tapTarget)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Dynamic(func() {
							typed := strings.TrimSpace(a.itemText.Get())
							cur := a.state.Entry
							if cur == nil {
								return
							}
							rows := cur.SearchItems(typed)
							for _, r := range rows[:min(len(rows), 6)] {
								a.chip(r.Item, r.Label, func() bool { return false }, true, func() {
									cur.ChooseItem(r.Item)
									done()
								}).Label("常用品項：" + r.Label)
							}
						})
					})
				})
			})
		})
	})
}

func (a *app) openCurrencyWheel(e *screen.Entry) {
	a.initSignals()
	currencies := e.Currencies()
	if len(currencies) == 0 {
		return
	}
	i := max(slices.IndexFunc(currencies, func(c screen.Choice) bool { return c.ID == e.Amount.Currency }), 0)
	a.wheelIndex.Set(i)
	a.currencyWheel = ui.NewScrollState()
	a.currencyWheel.ScrollTo(0, float32(i*wheelRow))
	a.choosingCurrency = true
	a.currencyOpen.Set(true)
	a.bump()
}

func (a *app) currencyDialog() {
	ui.Watch(a.currencyOpen.Get, func(open, _ bool) {
		a.choosingCurrency = open
	})
	ui.Dialog(a.currencyOpen, func(panel ui.Element) {
		e := a.state.Entry
		if e == nil {
			return
		}
		currencies := e.Currencies()
		if len(currencies) == 0 {
			return
		}
		a.dialogPanel(panel, dialogWidth)
		dialogTitle("幣別")
		ui.Column().Style(s.Width(s.Fill)).Children(func() { wheelList(a.currencyWheel, a.wheelIndex, currencies) })
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			a.pill("取消", false, false, nil, func() {
				a.choosingCurrency = false
				a.currencyOpen.Set(false)
			})
			a.pill("確定", true, false, nil, func() {
				idx := min(max(a.wheelIndex.Peek(), 0), len(currencies)-1)
				e.ChooseCurrency(currencies[idx].ID)
				a.choosingCurrency = false
				a.currencyOpen.Set(false)
				a.bump()
			}).Label("選這個幣別")
		})
	})
}

func (a *app) openDatePicker(e *screen.Entry) {
	a.initSignals()
	a.dateMonth.Set(e.Date[:min(len(e.Date), 7)])
	a.dateOpen.Set(true)
}

const datePickerWidth = 7*44 + 2*16

func (a *app) dateDialog() {
	ui.Dialog(a.dateOpen, func(panel ui.Element) {
		a.dialogPanel(panel, datePickerWidth)
		ui.Dynamic(func() {
			a.rev.Get()
			e := a.state.Entry
			month := a.dateMonth.Get()
			first, err := time.Parse("2006-01", month)
			if e == nil || err != nil {
				return
			}
			pick := func(date string) {
				a.platform.Haptic(HapticSelection)
				e.ChooseDate(date)
				a.dateOpen.Set(false)
				a.bump()
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				ui.Text(screen.MonthLabel(month)).Style(s.Grow(1), s.FontSize(17), s.FontWeight(s.Semibold), s.Padding(0, 0, 0, 8))
				ui.Row().Key("today").Style(s.Height(tapTarget), s.Padding(0, 8), s.Align(s.Center)).Role(ui.RoleButton).Label("今日").Focusable().OnClick(func() {
					pick(a.state.Today())
				}).Children(func() {
					ui.Text("今日").Style(s.FontSize(17), s.TextColor(s.Palette.Accent))
				})
				a.bareIcon("上個月", previousIcon, 20, nil, func() { a.dateMonth.Set(screen.ShiftMonth(month, -1)) })
				a.bareIcon("下個月", nextIcon, 20, nil, func() { a.dateMonth.Set(screen.ShiftMonth(month, 1)) })
			})
			days := s.Columns(s.Repeat(7, s.Fr(1)))
			ui.Box().Style(s.Width(s.Fill), days).Children(func() {
				for _, name := range weekdayNames {
					ui.Text(name).Style(s.TextAlign(s.Center), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				}
			})
			ui.Box().Key("days-"+month).Style(s.Width(s.Fill), days, s.AutoRows(s.Tracks(s.Fixed(tapTarget))), s.JustifyItems(s.Center), s.Align(s.Center)).Children(func() {
				start := first.AddDate(0, 0, -int(first.Weekday()))
				for i := range 42 {
					d := start.AddDate(0, 0, i)
					date := d.Format(time.DateOnly)
					inMonth := d.Month() == first.Month()
					on := date == e.Date
					today := date == a.state.Today()
					cell := ui.Row().Key(date).Style(s.Width(40), s.Height(40), s.Radius(capsule), s.Justify(s.Center), s.Align(s.Center),
						s.Background(a.color(func(r roles) s.Color {
							if on {
								return r.Accent
							}
							return s.Transparent
						})))
					if inMonth {
						cell.Role(ui.RoleButton).Label(fmt.Sprintf("%d 月 %d 日", d.Month(), d.Day())).Checked(on).Focusable().OnClick(func() { pick(date) })
					}
					cell.Children(func() {
						attrs := []s.Attr{s.FontSize(17), s.TextColor(a.color(func(r roles) s.Color {
							switch {
							case on:
								return r.AccentText
							case !inMonth:
								return r.TextMuted
							case today:
								return r.Accent
							}
							return r.Text
						}))}
						if on || today {
							attrs = append(attrs, s.FontWeight(s.Semibold))
						}
						if !inMonth {
							attrs = append(attrs, s.Opacity(0.4))
						}
						ui.Text(fmt.Sprint(d.Day())).Style(attrs...)
					})
				}
			})
		})
	})
}
