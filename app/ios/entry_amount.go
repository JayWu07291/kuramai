package main

import (
	"cmp"
	"slices"
	"strings"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	maxItemChips = 4
	formHeight   = 452
	amountIndent = 24 + 8 + 48 + 8
	formLine     = 36
)

var entryKinds = []rules.Kind{rules.KindExpense, rules.KindIncome, rules.KindTransfer}

func entrySending(e *screen.Entry) bool {
	return e.Change.Get().State == screen.ChangeSending
}

func (a *app) canSaveEntry(e *screen.Entry) bool {
	return a.state.SettingsReady() && !entrySending(e)
}

func (a *app) entryForm(e *screen.Entry, kind rules.Kind) {
	safe := ui.Current().SafeArea()
	panel := ui.Column().Key("form").Style(
		s.Position(s.Absolute), s.Left(0), s.Right(0),
		s.Bottom(func() s.Length { return s.Px(-safe.Get().Bottom) }),
		s.Padding(func() s.Edges { return s.Pad(12, pageX, max(safe.Get().Bottom, 16), pageX) }),
		s.Dynamic(func() s.Attr {
			if a.entry.sheet.Get().typing() {
				return s.Opacity(0)
			}
			return s.Attr{}
		}),
	).OnPointer(func(ui.PointerEvent) {})
	a.rounded(panel, surface, sheetRadius, sheetRadius, 0, 0).Children(func() {
		ui.Column().Key("form-body").Style(s.Width(s.Fill), s.Height(func() s.Length {
			h := float32(formHeight - 12)
			if kind != rules.KindTransfer && e.HasSecond() {
				h += formRow + 8
			}
			return s.Px(h)
		}), s.Gap(8)).Children(func() {
			if kind == rules.KindTransfer {
				a.transferAmounts(e)
				a.itemBox(e, kind, 44, true)
			} else {
				a.amountRow(e, kind)
				ui.Show(e.HasSecond, func() { a.paidRow(e) })
				a.itemChips(e)
			}
			a.datePill(e)
			a.formRows(e, kind)
			ui.Column().Key("push-ok").Style(s.Grow(1))
			ui.Row().Style(s.Width(s.Fill), s.NoShrink(true)).Children(func() {
				a.pill("OK", true, false, func() bool {
					return !a.canSaveEntry(e)
				}, a.saveEntry).Key("entry-save").Label("儲存")
			})
		})
	})
}

func (a *app) amountRow(e *screen.Entry, kind rules.Kind) {
	sending := func() bool { return entrySending(e) }
	ui.Row().Key("amount-row").Style(s.Width(s.Fill), s.Height(formRow), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
		ui.Icon(func() *ui.SVG { return categoryIcon(e.SubcategoryIcon(e.SubcategoryID.Get())) }).
			Style(append([]s.Attr{s.FontSize(24), s.TextColor(s.Palette.Accent), s.NoShrink(true)}, a.flyInto("icon")...)...)
		a.currencyTag("currency", e.Amount.Currency.Get, func() bool { return !sending() && len(e.Currencies()) > 0 }, func() { a.openCurrencyWheel(e) })
		a.amountBox(amountBox{
			key: "first", label: "金額",
			box: func() *screen.Calculator { return e.Amount },
			sub: func() string {
				if p := e.Amount.Problem(); p != "" {
					return p
				}
				return e.Converted()
			},
			bad:    func() bool { return e.Amount.Problem() != "" },
			active: func() bool { return e.Keypad.Get() && !e.SecondActive.Get() },
			off:    sending,
			width:  136, fly: true,
			choose: func() {
				e.ChooseSecond(false)
				e.Keypad.Set(true)
			},
		})
		a.itemBox(e, kind, 48, false)
	})
}

func (a *app) secondAmountBox(e *screen.Entry, symbol, sub func() string, width, height float32) {
	a.amountBox(amountBox{
		key: "second", labelFn: e.SecondLabel,
		box:    func() *screen.Calculator { return e.Second },
		symbol: symbol,
		sub:    sub,
		bad:    func() bool { return e.Second.Problem() != "" },
		active: func() bool { return e.Keypad.Get() && e.SecondActive.Get() },
		off:    func() bool { return entrySending(e) },
		width:  width,
		height: height,
		choose: func() {
			e.ChooseSecond(true)
			e.Keypad.Set(true)
		},
	})
}

func (a *app) paidRow(e *screen.Entry) {
	ui.Row().Key("paid-row").Style(s.Width(s.Fill), s.Height(formRow), s.Align(s.Center), s.Gap(8), s.Padding(0, 0, 0, amountIndent), s.NoShrink(true)).Children(func() {
		a.secondAmountBox(e, func() string { return "$" }, func() string {
			if p := e.Second.Problem(); p != "" {
				return p
			}
			return e.SecondCaption()
		}, 136, 0)
	})
}

func (a *app) currencyTag(key string, code func() string, open func() bool, choose func()) {
	off := func() bool { return open == nil || !open() }
	el := a.roundedBox(ui.Row().Key(key).Style(s.Width(48), s.Height(28), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)),
		raised, nil, tagRadius).Role(ui.RoleButton).Label(func() string { return "幣別 " + code() }).Disabled(off)
	if choose != nil {
		el.Focusable().OnClick(func() {
			if !ui.Untrack(off) {
				choose()
			}
		})
	}
	el.Children(func() {
		ui.Text(code).Style(s.FontSize(15), s.FontWeight(s.Semibold))
	})
}

type amountBox struct {
	key, label    string
	labelFn       func() string
	symbol, sub   func() string
	box           func() *screen.Calculator
	bad, active   func() bool
	off           func() bool
	mirror        bool
	onPage        bool
	shake         *ui.Animated
	fly           bool
	width, height float32
	choose        func()
}

func (a *app) amountBox(b amountBox) {
	h := b.height
	if h == 0 {
		h = 48
	}
	isBad := func() bool { return b.bad != nil && b.bad() }
	isActive := func() bool { return b.active != nil && b.active() }
	attrs := []s.Attr{s.Height(h), s.Padding(0, 12), s.Justify(s.Center), s.Align(s.Start), s.Overflow(s.Clip)}
	if b.shake != nil {
		attrs = append(attrs, ui.LivePose(ui.AnimatedPose{X: b.shake}))
	}
	if b.width > 0 {
		attrs = append(attrs, s.Width(b.width), s.NoShrink(true))
	} else {
		attrs = append(attrs, s.Grow(1), s.Basis(0), s.MinWidth(0))
	}
	fill := raised
	if b.onPage {
		fill = surface
	}
	el := a.roundedBox(ui.Column().Key(b.key).Style(attrs...), fill, func() ringKind {
		switch {
		case isBad():
			return ringDanger
		case isActive():
			return ringAccent
		}
		return ringNone
	}, inputRadius)
	if b.labelFn != nil {
		el.Label(b.labelFn)
	} else {
		el.Label(b.label)
	}
	if b.off != nil {
		el.Disabled(b.off)
	}
	if b.choose != nil {
		el.Role(ui.RoleButton).Focusable().OnClick(func() {
			if b.off == nil || !ui.Untrack(b.off) {
				b.choose()
			}
		})
	}
	el.Children(func() {
		textAttrs := []s.Attr{s.FontSize(17), s.SingleLine(true), s.TextColor(a.color(func(r roles) s.Color {
			box := b.box()
			if box == nil {
				return r.TextMuted
			}
			blank := box.Display() == "0" && box.Operator() == ""
			if blank || box.Dim() || b.mirror {
				return r.TextMuted
			}
			return r.Text
		}))}
		if b.fly {
			textAttrs = append(textAttrs, a.flyInto("amount")...)
		}
		ui.Text(func() string {
			box := b.box()
			if box == nil {
				return ""
			}
			sym := ""
			if b.symbol != nil {
				sym = b.symbol()
			}
			sym = cmp.Or(sym, screen.CurrencySymbol(box.Currency.Get()))
			return sym + box.Display()
		}).Style(textAttrs...)
		if b.sub != nil {
			ui.Show(func() bool { return b.sub() != "" }, func() {
				ui.Text(b.sub).Style(s.FontSize(13), s.SingleLine(true), s.TextColor(a.color(func(r roles) s.Color {
					if isBad() {
						return r.Danger
					}
					return r.TextMuted
				})))
			})
		}
	})
}

func (a *app) itemBox(e *screen.Entry, kind rules.Kind, height float32, full bool) {
	sending := func() bool { return entrySending(e) }
	placeholder := func() string {
		if kind == rules.KindTransfer {
			return "品項"
		}
		return cmp.Or(e.SubcategoryName(), "品項")
	}
	attrs := []s.Attr{s.Height(height), s.Padding(0, 12), s.Align(s.Center), s.MinWidth(0)}
	if full {
		attrs = append(attrs, s.Width(s.Fill), s.NoShrink(true))
	} else {
		attrs = append(attrs, s.Grow(1), s.Basis(0))
	}
	a.roundedBox(ui.Row().Key("item").Style(attrs...), raised, nil, inputRadius).Role(ui.RoleButton).Label("品項").Disabled(sending).Focusable().OnClick(func() {
		if !ui.Untrack(sending) {
			a.openSheet(e, sheetItemText)
		}
	}).Children(func() {
		ui.Text(func() string {
			if text := e.Item.Get(); text != "" {
				return text
			}
			return placeholder()
		}).Style(append([]s.Attr{s.FontSize(17), s.SingleLine(true), s.TextColor(a.color(func(r roles) s.Color {
			if e.Item.Get() == "" {
				return r.TextMuted
			}
			return r.Text
		}))}, a.flyInto("title")...)...)
	})
}

func (a *app) flyInto(part string) []s.Attr {
	e := a.state.EntryState.Entry.Peek()
	if e == nil || !a.entry.grow || e.TxID() == "" {
		return nil
	}
	return []s.Attr{flyFrom(a.entry.flyScope, e.TxID(), part, "row-into-page")}
}

func (a *app) transferAmounts(e *screen.Entry) {
	ui.Row().Key("transfer-amounts").Style(s.Width(s.Fill), s.Height(formRow), s.Align(s.Center), s.Gap(4), s.NoShrink(true)).Children(func() {
		a.currencyTag("currency", e.Amount.Currency.Get, nil, nil)
		a.amountBox(amountBox{
			key: "first", label: "金額",
			box:    func() *screen.Calculator { return e.Amount },
			sub:    func() string { return cmp.Or(e.Amount.Problem(), e.FxGainLoss(), " ") },
			bad:    func() bool { return e.Amount.Problem() != "" },
			active: func() bool { return e.Keypad.Get() && !e.SecondActive.Get() },
			off:    func() bool { return entrySending(e) },
			height: formRow,
			choose: func() {
				e.ChooseSecond(false)
				e.Keypad.Set(true)
			},
		})
		ui.Icon(transferIcon).Style(s.FontSize(22), s.TextColor(s.Palette.TextMuted), s.Width(24), s.NoShrink(true))
		ui.Show(e.HasSecond, func() {
			a.currencyTag("second-currency", e.Second.Currency.Get, nil, nil)
			a.secondAmountBox(e, nil, func() string { return cmp.Or(e.Second.Problem(), e.ExchangeRate(), " ") }, 0, formRow)
		})
		ui.Show(func() bool { return !e.HasSecond() }, func() {
			a.currencyTag("mirror-currency", e.Amount.Currency.Get, nil, nil)
			a.amountBox(amountBox{
				key: "mirror-second", label: "轉入金額",
				box:    func() *screen.Calculator { return e.Amount },
				sub:    func() string { return " " },
				mirror: true, height: formRow,
			})
		})
	})
}

func (a *app) itemChips(e *screen.Entry) {
	sending := func() bool { return entrySending(e) }
	sel := ui.NewSelector(e.Item)
	chips := func() []screen.ItemRow {
		items := e.FrequentItems()
		return items[:min(len(items), maxItemChips)]
	}
	ui.Row().Key("item-chips").Style(s.Width(s.Fill), s.Height(tapTarget), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
		ui.ScrollView().Scrollbars(false).Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.ForStore(chips, func(r screen.ItemRow) string { return r.Item }, func(st *ui.Store[screen.ItemRow]) {
					itemKey := st.Peek().Item
					label := st.Select(func(r *screen.ItemRow) string { return r.Label })
					a.chipOf(itemKey, label.Get, func() string { return "常用品項：" + label.Get() },
						func() bool { return sel.Is(itemKey) }, true, func() {
							if ui.Untrack(sending) {
								return
							}
							item := itemKey
							if item == e.Item.Peek() {
								item = ""
							}
							e.ChooseItem(item)
						}).Disabled(sending)
				})
			})
		})
		ui.Show(func() bool { return len(e.FrequentItems()) > 0 }, func() {
			ui.Row().Key("more-items").Style(s.Height(tapTarget), s.Padding(0, 0, 0, 4), s.Align(s.Center), s.NoShrink(true)).
				Role(ui.RoleButton).Label("更多品項").Disabled(sending).Focusable().OnClick(func() {
				if !ui.Untrack(sending) {
					a.openSheet(e, sheetItems)
				}
			}).Children(func() {
				ui.Text("更多").Style(s.FontSize(15), s.TextColor(s.Palette.Accent))
			})
		})
	})
}

func (a *app) datePill(e *screen.Entry) {
	sending := func() bool { return entrySending(e) }
	a.rounded(ui.Row().Key("date").Style(s.Width(s.Fill), s.Height(tapTarget), s.Align(s.Center), s.NoShrink(true)), raised, capsule).Children(func() {
		a.bareIcon("前一天", previousIcon, 18, nil, func() {
			e.ShiftDate(-1)
		}).Style(s.Width(40)).Disabled(sending)
		ui.Row().Key("pick-date").Style(s.Grow(1), s.Basis(0), s.Height(tapTarget), s.Justify(s.Center), s.Align(s.Center), s.Gap(8)).
			Role(ui.RoleButton).Label(func() string { return "交易日 " + e.DateTitle() + "，選擇日期" }).Disabled(sending).Focusable().OnClick(func() {
			if !ui.Untrack(sending) {
				a.openDatePicker(e)
			}
		}).Children(func() {
			ui.Icon(calendarIcon).Style(s.FontSize(20), s.TextColor(s.Palette.TextMuted))
			ui.Text(e.DateTitle).Style(s.FontSize(17), s.SingleLine(true))
		})
		a.bareIcon("後一天", nextIcon, 18, nil, func() {
			e.ShiftDate(1)
		}).Style(s.Width(40)).Disabled(sending)
	})
}

type formRowSpec struct {
	key, label string
	value      func() string
	icon       *ui.SVG
	set        func() bool
	chevron    bool
	open       func()
}

func (a *app) formRows(e *screen.Entry, kind rules.Kind) {
	var rows []formRowSpec
	if kind != rules.KindTransfer {
		rows = append(rows, formRowSpec{
			key: "payment", label: payLabel(kind), icon: walletIcon, chevron: true,
			value: func() string { return paymentText(e, kind) },
			set: func() bool {
				_, ok := choiceName(e.Accounts(), e.AccountID.Get())
				return ok
			},
			open: func() { a.openSheet(e, sheetPayment) },
		})
		rows = append(rows, formRowSpec{
			key: "merchant", label: "店家", icon: storeIcon, chevron: true,
			value: func() string {
				m, _ := choiceName(e.Merchants(), e.MerchantID.Get())
				return cmp.Or(m, "無")
			},
			set: func() bool {
				_, ok := choiceName(e.Merchants(), e.MerchantID.Get())
				return ok
			},
			open: func() { a.openSheet(e, sheetMerchant) },
		})
	}
	rows = append(rows, formRowSpec{
		key: "tags", label: "標籤", icon: tagIcon, chevron: true,
		value: func() string { return cmp.Or(tagText(e), "無") },
		set:   func() bool { return tagText(e) != "" },
		open:  func() { a.openSheet(e, sheetTags) },
	})
	rows = append(rows, formRowSpec{
		key: "note", label: "備註", icon: noteIcon,
		value: func() string { return cmp.Or(strings.TrimSpace(e.Note.Get()), "無") },
		set:   func() bool { return strings.TrimSpace(e.Note.Get()) != "" },
		open:  func() { a.openSheet(e, sheetNote) },
	})
	sending := func() bool { return entrySending(e) }
	ui.Column().Key("rows").Style(s.Width(s.Fill), s.NoShrink(true)).Children(func() {
		for i, r := range rows {
			ui.Row().Key(r.key).Style(s.Width(s.Fill), s.Height(formRow), s.Align(s.Center), s.Gap(12), s.Position(s.Relative), s.Pressed(s.Opacity(0.6))).
				Role(ui.RoleButton).Label(r.label).Disabled(sending).Focusable().OnClick(func() {
				if !ui.Untrack(sending) {
					r.open()
				}
			}).Children(func() {
				ui.Icon(r.icon).Style(s.FontSize(22), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				ui.Text(r.label).Style(s.FontSize(17), s.Width(48), s.NoShrink(true))
				ui.Text(r.value).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextAlign(s.End), s.FontSize(17), s.SingleLine(true), s.TextColor(a.color(func(rl roles) s.Color {
					if !r.set() {
						return rl.TextMuted
					}
					return rl.Text
				})))
				if r.chevron {
					ui.Icon(nextIcon).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				} else {
					ui.Row().Style(s.Width(16), s.NoShrink(true))
				}
				if i < len(rows)-1 {
					ui.Row().Style(s.Position(s.Absolute), s.Left(formLine), s.Right(0), s.Bottom(0), s.Height(1), s.Background(s.Palette.Border))
				}
			})
		}
	})
}

func choiceName(choices []screen.Choice, id string) (string, bool) {
	if i := slices.IndexFunc(choices, func(c screen.Choice) bool { return c.ID == id }); id != "" && i >= 0 {
		return choices[i].Name, true
	}
	return "", false
}

func paymentText(e *screen.Entry, kind rules.Kind) string {
	name, ok := choiceName(e.Accounts(), e.AccountID.Get())
	if !ok {
		name = accountTitle(kind)
	}
	if m := e.Method.Get(); len(e.Methods()) > 1 && m != "" {
		name += "・" + m.Label()
	}
	return name
}

func payLabel(k rules.Kind) string {
	if k == rules.KindIncome {
		return "存入"
	}
	return "付款"
}

func accountTitle(k rules.Kind) string {
	return map[rules.Kind]string{rules.KindExpense: "付款帳戶", rules.KindIncome: "存入帳戶", rules.KindTransfer: "轉出帳戶"}[k]
}

func tagText(e *screen.Entry) string {
	tagIDs := e.TagIDs.Get()
	var names []string
	for _, tag := range e.Tags() {
		if slices.Contains(tagIDs, tag.ID) {
			names = append(names, tag.Name)
		}
	}
	return strings.Join(names, "、")
}

func (a *app) entryPad(e *screen.Entry) {
	sending := func() bool { return entrySending(e) }
	safe := ui.Current().SafeArea()
	ui.Show(func() bool {
		return e.Keypad.Get() && !a.entry.sheet.Get().typing()
	}, func() {
		offset := ui.NewSignal(ui.Point{})
		const away = 640
		panel := ui.Column().Key("pad").Style(
			s.Position(s.Absolute), s.Left(0), s.Right(0),
			s.Bottom(func() s.Length { return s.Px(-safe.Get().Bottom) }),
			s.Padding(func() s.Edges { return s.Pad(0, pageX, max(safe.Get().Bottom, 16), pageX) }),
			ui.Animate(enterExit("slide-in", "slide-out", ui.Transition{Pose: true})),
			s.Enter(s.TranslatePercent(0, 100)), s.Exit(s.TranslatePercent(0, 100)),
		).Draggable(offset, ui.DraggableOptions{
			Axis:   s.Vertical,
			Bounds: &ui.Rect{H: away},
			Snap: func(p ui.Point) ui.Point {
				if !ui.Untrack(sending) && p.Y > 80 {
					return ui.Point{Y: away}
				}
				return ui.Point{}
			},
			OnSettle: func(p ui.Point) {
				if !ui.Untrack(sending) && p.Y > 0 {
					e.Keypad.Set(false)
				}
			},
		})
		a.rounded(panel, surface, sheetRadius, sheetRadius, 0, 0).Children(func() {
			ui.Row().Key("grabber").Style(s.Width(s.Fill), s.Height(20), s.Justify(s.Center), s.Align(s.Center)).Label("往下滑關掉計算機").Children(func() {
				a.roundedBox(ui.Row().Style(s.Width(36), s.Height(5)), func(r roles) s.Color { return r.TextMuted }, nil, capsule)
			})
			a.calculator(e.ActiveBox, e.Press, func() bool {
				return a.canSaveEntry(e)
			}, a.saveEntry, sending)
		})
	})
}
