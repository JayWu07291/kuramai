package main

import (
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type calcKey struct {
	id, name string
	key      screen.CalcKey
}

var calcRows = [][]calcKey{
	{{"7", "7", "7"}, {"8", "8", "8"}, {"9", "9", "9"}, {"divide", "÷", screen.KeyDivide}, {"clear", "AC", screen.KeyClear}},
	{{"4", "4", "4"}, {"5", "5", "5"}, {"6", "6", "6"}, {"times", "×", screen.KeyTimes}, {"back", "退格", screen.KeyBack}},
	{{"1", "1", "1"}, {"2", "2", "2"}, {"3", "3", "3"}, {"plus", "+", screen.KeyPlus}},
	{{"00", "00", "00"}, {"0", "0", "0"}, {"dot", ".", screen.KeyDot}, {"minus", "−", screen.KeyMinus}},
}

const (
	keySize = 56
	keyGap  = 8
)

func (a *app) calculator(box func() *screen.Calculator, press func(screen.CalcKey), canSave func() bool, save func(), locked func() bool) {
	isLocked := func() bool { return locked != nil && locked() }
	op := ui.NewMemo(func() screen.CalcKey {
		if b := box(); b != nil {
			return b.Operator()
		}
		return ""
	})
	opSel := ui.NewSelector(op)
	equals := func() bool { return op.Get() != "" }
	okText := func() string {
		if b := box(); b != nil {
			return b.OKText()
		}
		return "OK"
	}
	off := func() bool { return isLocked() || (!equals() && !canSave()) }

	ui.Box().Key("keys").Style(s.Columns(s.Repeat(5, s.Fr(1))), s.AutoRows(s.Tracks(s.Fixed(keySize))), s.Gap(keyGap), s.JustifyItems(s.Center), s.Width(s.Fill)).Children(func() {
		for row, keys := range calcRows {
			for col, k := range keys {
				a.calcButton(k, opSel, isLocked, row+1, col+1).Disabled(isLocked).OnClick(func() {
					if !ui.Untrack(isLocked) {
						press(k.key)
					}
				})
			}
		}
		a.roundedBox(ui.Row().Key("calc-ok").Style(
			s.Width(keySize), s.Height(2*keySize+keyGap), s.Justify(s.Center), s.Align(s.Center),
			s.Pressed(s.Opacity(0.8)), s.RowStart(3), s.ColumnStart(5), s.RowSpan(2),
		), func(r roles) s.Color {
			if off() {
				return r.PrimaryDisabled
			}
			return r.Accent
		}, nil, capsule).Role(ui.RoleButton).Label(okText).Disabled(off).Focusable().OnClick(func() {
			switch {
			case ui.Untrack(isLocked):
				return
			case ui.Untrack(equals):
				press(screen.KeyEquals)
			case !ui.Untrack(off):
				save()
			}
		}).Children(func() {
			ui.Text(okText).Style(s.FontSize(17), s.FontWeight(s.Semibold), s.TextColor(a.color(func(r roles) s.Color {
				if off() {
					return r.PrimaryDisabledText
				}
				return r.AccentText
			})))
		})
	})
}

func (a *app) calcButton(k calcKey, opSel *ui.Selector[screen.CalcKey], locked func() bool, row, col int) ui.Element {
	operatorKey := k.key == screen.KeyPlus || k.key == screen.KeyMinus || k.key == screen.KeyTimes || k.key == screen.KeyDivide
	on := func() bool { return operatorKey && opSel.Is(k.key) }
	fg := a.color(func(r roles) s.Color {
		switch {
		case locked():
			return r.TextMuted
		case on():
			return r.AccentText
		case operatorKey || k.key == screen.KeyBack || k.key == screen.KeyClear:
			return r.Accent
		}
		return r.Text
	})
	el := a.roundedBox(ui.Row().Key("calc-"+k.id).Style(s.Width(keySize), s.Height(keySize), s.Justify(s.Center), s.Align(s.Center),
		s.Pressed(s.Opacity(0.7)), s.BorderWidth(1), s.BorderColor(a.color(func(r roles) s.Color {
			if !locked() {
				return s.Transparent
			}
			if on() {
				return r.Accent
			}
			return r.Border
		})), s.RowStart(row), s.ColumnStart(col)), func(r roles) s.Color {
		switch {
		case locked():
			return r.Surface
		case on():
			return r.Accent
		}
		return r.Raised
	}, nil, circle).Role(ui.RoleButton).Label(k.name).Focusable()
	if operatorKey {
		el.Checked(on)
	}
	return el.Children(func() {
		if k.key == screen.KeyBack {
			ui.Icon(backspaceIcon).Style(s.FontSize(24), s.TextColor(fg))
			return
		}
		ui.Text(k.name).Style(s.FontSize(22), s.TextColor(fg))
	})
}
