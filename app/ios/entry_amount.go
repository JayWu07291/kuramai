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

func (a *app) entryForm() {
	safe := ui.Current().SafeArea()
	panel := ui.Column().Key("form").Style(
		s.Position(s.Absolute), s.Left(0), s.Right(0),
		s.Bottom(func() s.Length { return s.Px(-safe.Get().Bottom) }),
		s.Padding(func() s.Edges { return s.Pad(12, pageX, max(safe.Get().Bottom, 16), pageX) }),
		s.Dynamic(func() s.Attr {
			if a.sheetSig.Get().typing() {
				return s.Opacity(0)
			}
			return s.Attr{}
		}),
	).OnPointer(func(ui.PointerEvent) {})
	a.smoothFill(panel, surface, sheetRadius, sheetRadius, 0, 0).Children(func() {
		ui.Box().Key("form-pages").Style(s.Width(s.Fill), s.Position(s.Relative), s.Overflow(s.Clip), s.Height(func() s.Length {
			a.rev.Get()
			h := float32(formHeight - 12)
			if e := a.state.Entry; e != nil && e.Kind != rules.KindTransfer && e.HasSecond() {
				h += formRow + 8
			}
			return s.Px(h)
		})).Children(func() {
			a.kindSlide("form", []s.Attr{s.Gap(8)}, func() {
				ui.Dynamic(func() {
					a.rev.Get()
					e := a.state.Entry
					if e == nil {
						return
					}
					if e.Kind == rules.KindTransfer {
						a.transferAmounts(e)
						a.itemBox(e, 44, true)
					} else {
						a.amountRow(e)
						if e.HasSecond() {
							a.paidRow(e)
						}
						a.itemChips(e)
					}
					a.datePill(e)
					a.formRows(e)
					ui.Column().Key("push-ok").Style(s.Grow(1))
					ui.Row().Style(s.Width(s.Fill), s.NoShrink(true)).Children(func() {
						a.pill("OK", true, false, func() bool {
							a.rev.Get()
							return !a.state.SettingsReady()
						}, a.saveEntry).Label("儲存")
					})
				})
			})
		})
	})
}

func (a *app) entryKind() rules.Kind {
	a.rev.Get()
	if a.state.Entry == nil {
		return ""
	}
	return a.state.Entry.Kind
}

func (a *app) kindSlide(key string, attrs []s.Attr, page func()) {
	first := true
	ui.DynamicOn(a.entryKind, func(k rules.Kind) {
		style := append([]s.Attr{s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0)}, attrs...)
		style = append(style, slideAcross(a.kindDir, !first)...)
		first = false
		ui.Column().Key(key + "-" + string(k)).Style(style...).Children(page)
	})
}

func slideAcross(dir *ui.Signal[float32], enter bool) []s.Attr {
	attrs := []s.Attr{
		ui.Animate(&ui.Transition{Animation: motion("indicator").animation(), Pose: true}),
		s.Dynamic(func() s.Attr { return s.Exit(s.TranslatePercent(-100*dir.Get(), 0)) }),
	}
	if enter {
		attrs = append(attrs, s.Enter(s.TranslatePercent(100*dir.Peek(), 0)))
	}
	return attrs
}

func (a *app) amountRow(e *screen.Entry) {
	ui.Row().Key("amount-row").Style(s.Width(s.Fill), s.Height(formRow), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
		ui.Icon(categoryIcon(e.SubcategoryIcon(e.SubcategoryID))).Style(s.FontSize(24), s.TextColor(s.Palette.Accent), s.NoShrink(true))
		a.currencyTag(e.Amount.Currency, len(e.Currencies()) > 0, func() { a.openCurrencyWheel(e) })
		sub, bad := e.Converted(), false
		if p := e.Amount.Problem(); p != "" {
			sub, bad = p, true
		}
		a.amountBox(amountBox{key: "first", label: "金額", box: e.Amount, sub: sub, bad: bad, active: e.Keypad && !e.SecondActive, width: 136, choose: func() {
			e.ChooseSecond(false)
			e.Keypad = true
			a.bump()
		}})
		a.itemBox(e, 48, false)
	})
}

func (a *app) paidRow(e *screen.Entry) {
	ui.Row().Key("paid-row").Style(s.Width(s.Fill), s.Height(formRow), s.Align(s.Center), s.Gap(8), s.Padding(0, 0, 0, amountIndent), s.NoShrink(true)).Children(func() {
		sub, bad := e.SecondCaption(), false
		if p := e.Second.Problem(); p != "" {
			sub, bad = p, true
		}
		a.amountBox(amountBox{key: "second", label: e.SecondLabel(), box: e.Second, symbol: "$", sub: sub, bad: bad, active: e.Keypad && e.SecondActive, width: 136, choose: func() {
			e.ChooseSecond(true)
			e.Keypad = true
			a.bump()
		}})
	})
}

func (a *app) currencyTag(code string, open bool, choose func()) {
	el := a.smoothBox(ui.Row().Key("currency").Style(s.Width(48), s.Height(28), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)),
		raised, nil, tagRadius).Role(ui.RoleButton).Label("幣別 " + code)
	if open {
		el.Focusable().OnClick(choose)
	} else {
		el.Disabled(true)
	}
	el.Children(func() {
		ui.Text(code).Style(s.FontSize(15), s.FontWeight(s.Semibold))
	})
}

type amountBox struct {
	key, label, symbol, sub string
	box                     screen.Calculator
	bad, active, mirror     bool
	width, height           float32
	choose                  func()
}

func (a *app) amountBox(b amountBox) {
	h := b.height
	if h == 0 {
		h = 48
	}
	symbol := cmp.Or(b.symbol, screen.CurrencySymbol(b.box.Currency))
	blank := b.box.Display() == "0" && b.box.Operator() == ""
	attrs := []s.Attr{s.Height(h), s.Padding(0, 12), s.Justify(s.Center), s.Align(s.Start), s.Overflow(s.Clip)}
	if b.width > 0 {
		attrs = append(attrs, s.Width(b.width), s.NoShrink(true))
	} else {
		attrs = append(attrs, s.Grow(1), s.Basis(0), s.MinWidth(0))
	}
	ring := ringNone
	if b.active {
		ring = ringAccent
	}
	el := a.smoothBox(ui.Column().Key(b.key).Style(attrs...), raised, func() ringKind { return ring }, inputRadius).Label(b.label)
	if b.choose != nil {
		el.Role(ui.RoleButton).Focusable().OnClick(b.choose)
	}
	el.Children(func() {
		color := s.Palette.Text
		if blank || b.box.Dim() || b.mirror {
			color = s.Palette.TextMuted
		}
		ui.Text(symbol+b.box.Display()).Style(s.FontSize(17), s.SingleLine(true), s.TextColor(color))
		if b.sub != "" {
			subColor := s.Palette.TextMuted
			if b.bad {
				subColor = s.Palette.Danger
			}
			ui.Text(b.sub).Style(s.FontSize(13), s.SingleLine(true), s.TextColor(subColor))
		}
	})
}

func (a *app) itemBox(e *screen.Entry, height float32, full bool) {
	placeholder := "品項"
	if e.Kind != rules.KindTransfer {
		placeholder = cmp.Or(e.SubcategoryName(), "品項")
	}
	attrs := []s.Attr{s.Height(height), s.Padding(0, 12), s.Align(s.Center), s.MinWidth(0)}
	if full {
		attrs = append(attrs, s.Width(s.Fill), s.NoShrink(true))
	} else {
		attrs = append(attrs, s.Grow(1), s.Basis(0))
	}
	a.smoothBox(ui.Row().Key("item").Style(attrs...), raised, nil, inputRadius).Role(ui.RoleButton).Label("品項").Focusable().OnClick(func() {
		a.openSheet(e, sheetItemText)
	}).Children(func() {
		text, color := e.Item, s.Palette.Text
		if text == "" {
			text, color = placeholder, s.Palette.TextMuted
		}
		ui.Text(text).Style(s.FontSize(17), s.SingleLine(true), s.TextColor(color))
	})
}

func (a *app) transferAmounts(e *screen.Entry) {
	ui.Row().Key("transfer-amounts").Style(s.Width(s.Fill), s.Height(formRow), s.Align(s.Center), s.Gap(4), s.NoShrink(true)).Children(func() {
		a.currencyTag(e.Amount.Currency, false, nil)
		a.amountBox(amountBox{key: "first", label: "金額", box: e.Amount, sub: cmp.Or(e.Amount.Problem(), e.FxGainLoss(), " "), bad: e.Amount.Problem() != "", active: e.Keypad && !e.SecondActive, height: formRow, choose: func() {
			e.ChooseSecond(false)
			e.Keypad = true
			a.bump()
		}})
		ui.Icon(transferIcon).Style(s.FontSize(22), s.TextColor(s.Palette.TextMuted), s.Width(24), s.NoShrink(true))
		if e.HasSecond() {
			a.currencyTag(e.Second.Currency, false, nil)
			a.amountBox(amountBox{key: "second", label: e.SecondLabel(), box: e.Second, sub: cmp.Or(e.Second.Problem(), e.ExchangeRate(), " "), bad: e.Second.Problem() != "", active: e.Keypad && e.SecondActive, height: formRow, choose: func() {
				e.ChooseSecond(true)
				e.Keypad = true
				a.bump()
			}})
			return
		}
		a.currencyTag(e.Amount.Currency, false, nil)
		a.amountBox(amountBox{key: "second", label: "轉入金額", box: e.Amount, sub: " ", mirror: true, height: formRow})
	})
}

func (a *app) itemChips(e *screen.Entry) {
	items := e.FrequentItems()
	ui.Row().Key("item-chips").Style(s.Width(s.Fill), s.Height(tapTarget), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
		ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				for _, r := range items[:min(len(items), maxItemChips)] {
					a.chip(r.Item, r.Label, func() bool { return r.Item == e.Item }, true, func() {
						item := r.Item
						if item == e.Item {
							item = ""
						}
						e.ChooseItem(item)
						a.bump()
					}).Label("常用品項：" + r.Label)
				}
			})
		})
		if len(items) > 0 {
			ui.Row().Key("more-items").Style(s.Height(tapTarget), s.Padding(0, 0, 0, 4), s.Align(s.Center), s.NoShrink(true)).
				Role(ui.RoleButton).Label("更多品項").Focusable().OnClick(func() { a.openSheet(e, sheetItems) }).Children(func() {
				ui.Text("更多").Style(s.FontSize(15), s.TextColor(s.Palette.Accent))
			})
		}
	})
}

func (a *app) datePill(e *screen.Entry) {
	a.smoothFill(ui.Row().Key("date").Style(s.Width(s.Fill), s.Height(tapTarget), s.Align(s.Center), s.Radius(capsule), s.NoShrink(true)), raised, capsule).Children(func() {
		a.bareIcon("前一天", previousIcon, 18, nil, func() {
			e.ShiftDate(-1)
			a.bump()
		}).Style(s.Width(40))
		ui.Row().Key("pick-date").Style(s.Grow(1), s.Basis(0), s.Height(tapTarget), s.Justify(s.Center), s.Align(s.Center), s.Gap(8)).
			Role(ui.RoleButton).Label("交易日 " + e.DateTitle() + "，選擇日期").Focusable().OnClick(func() { a.openDatePicker(e) }).Children(func() {
			ui.Icon(calendarIcon).Style(s.FontSize(20), s.TextColor(s.Palette.TextMuted))
			ui.Text(e.DateTitle()).Style(s.FontSize(17), s.SingleLine(true))
		})
		a.bareIcon("後一天", nextIcon, 18, nil, func() {
			e.ShiftDate(1)
			a.bump()
		}).Style(s.Width(40))
	})
}

type formRowSpec struct {
	key, label, value string
	icon              *ui.SVG
	set, chevron      bool
	open              func()
}

func (a *app) formRows(e *screen.Entry) {
	var rows []formRowSpec
	if e.Kind != rules.KindTransfer {
		rows = append(rows, formRowSpec{key: "payment", label: payLabel(e.Kind), value: paymentText(e), icon: walletIcon, set: true, chevron: true, open: func() { a.openSheet(e, sheetPayment) }})
		merchant, set := choiceName(e.Merchants(), e.MerchantID)
		rows = append(rows, formRowSpec{key: "merchant", label: "店家", value: cmp.Or(merchant, "無"), icon: storeIcon, set: set, chevron: true, open: func() { a.openSheet(e, sheetMerchant) }})
	}
	tags := tagText(e)
	rows = append(rows, formRowSpec{key: "tags", label: "標籤", value: cmp.Or(tags, "無"), icon: tagIcon, set: tags != "", chevron: true, open: func() { a.openSheet(e, sheetTags) }})
	note := strings.TrimSpace(e.Note)
	rows = append(rows, formRowSpec{key: "note", label: "備註", value: cmp.Or(note, "無"), icon: noteIcon, set: note != "", open: func() { a.openSheet(e, sheetNote) }})
	ui.Column().Key("rows").Style(s.Width(s.Fill), s.NoShrink(true)).Children(func() {
		for i, r := range rows {
			ui.Row().Key(r.key).Style(s.Width(s.Fill), s.Height(formRow), s.Align(s.Center), s.Gap(12), s.Position(s.Relative), s.Pressed(s.Opacity(0.6))).
				Role(ui.RoleButton).Label(r.label).Focusable().OnClick(r.open).Children(func() {
				ui.Icon(r.icon).Style(s.FontSize(22), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				ui.Text(r.label).Style(s.FontSize(17), s.Width(48), s.NoShrink(true))
				color := s.Palette.Text
				if !r.set {
					color = s.Palette.TextMuted
				}
				ui.Text(r.value).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextAlign(s.End), s.FontSize(17), s.SingleLine(true), s.TextColor(color))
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

func paymentText(e *screen.Entry) string {
	name, ok := choiceName(e.Accounts(), e.AccountID)
	if !ok {
		name = accountTitle(e.Kind)
	}
	if len(e.Methods()) > 1 && e.Method != "" {
		name += "・" + e.Method.Label()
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
	var names []string
	for _, tag := range e.Tags() {
		if slices.Contains(e.TagIDs, tag.ID) {
			names = append(names, tag.Name)
		}
	}
	return strings.Join(names, "、")
}

func activeBox(e *screen.Entry) screen.Calculator {
	if e.SecondActive && e.HasSecond() {
		return e.Second
	}
	return e.Amount
}

func (a *app) entryPad() {
	safe := ui.Current().SafeArea()
	ui.Show(func() bool {
		a.rev.Get()
		e := a.state.Entry
		return e != nil && e.Keypad && !a.sheetSig.Get().typing()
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
				if p.Y > 80 {
					return ui.Point{Y: away}
				}
				return ui.Point{}
			},
			OnSettle: func(p ui.Point) {
				if e := a.state.Entry; e != nil && p.Y > 0 {
					e.Keypad = false
					a.bump()
				}
			},
		})
		a.smoothFill(panel, surface, sheetRadius, sheetRadius, 0, 0).Children(func() {
			ui.Row().Key("grabber").Style(s.Width(s.Fill), s.Height(20), s.Justify(s.Center), s.Align(s.Center)).Label("往下滑關掉計算機").Children(func() {
				ui.Row().Style(s.Width(36), s.Height(5), s.Radius(capsule), s.Background(s.Palette.TextMuted))
			})
			ui.Dynamic(func() {
				a.rev.Get()
				e := a.state.Entry
				if e == nil {
					return
				}
				a.calculator(activeBox(e), func(k screen.CalcKey) {
					e.Press(k)
					a.bump()
				}, a.state.SettingsReady(), a.saveEntry)
			})
		})
	})
}
