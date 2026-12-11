package main

import (
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type calcKey struct {
	name string
	key  screen.CalcKey
}

var calcRows = [][]calcKey{
	{{"7", "7"}, {"8", "8"}, {"9", "9"}, {"÷", screen.KeyDivide}, {"AC", screen.KeyClear}},
	{{"4", "4"}, {"5", "5"}, {"6", "6"}, {"×", screen.KeyTimes}, {"退格", screen.KeyBack}},
	{{"1", "1"}, {"2", "2"}, {"3", "3"}, {"+", screen.KeyPlus}},
	{{"00", "00"}, {"0", "0"}, {".", screen.KeyDot}, {"−", screen.KeyMinus}},
}

const (
	keySize = 56
	keyGap  = 8
)

func (a *app) calculator(box screen.Calculator, press func(screen.CalcKey), canSave bool, save func()) {
	ui.Box().Key("keys").Style(s.Columns(s.Repeat(5, s.Fr(1))), s.AutoRows(s.Tracks(s.Fixed(keySize))), s.Gap(keyGap), s.JustifyItems(s.Center), s.Width(s.Fill)).Children(func() {
		for row, keys := range calcRows {
			for col, k := range keys {
				a.calcButton(k, box.Operator(), row+1, col+1).OnClick(func() {
					press(k.key)
				})
			}
		}
		ok := box.OKText()
		equals := box.Operator() != ""
		off := !equals && !canSave
		ui.Row().Key("ok").Style(
			s.Width(keySize), s.Height(2*keySize+keyGap), s.Radius(capsule), s.Justify(s.Center), s.Align(s.Center),
			s.Pressed(s.Opacity(0.8)), s.RowStart(3), s.ColumnStart(5), s.RowSpan(2),
			s.Background(a.color(func(r roles) s.Color {
				if off {
					return r.PrimaryDisabled
				}
				return r.Accent
			})),
		).Role(ui.RoleButton).Label(ok).Disabled(off).Focusable().OnClick(func() {
			switch {
			case equals:
				press(screen.KeyEquals)
			case !off:
				save()
			}
		}).Children(func() {
			ui.Text(ok).Style(s.FontSize(17), s.FontWeight(s.Semibold), s.TextColor(a.color(func(r roles) s.Color {
				if off {
					return r.PrimaryDisabledText
				}
				return r.AccentText
			})))
		})
	})
}

func (a *app) calcButton(k calcKey, operator screen.CalcKey, row, col int) ui.Element {
	operatorKey := k.key == screen.KeyPlus || k.key == screen.KeyMinus || k.key == screen.KeyTimes || k.key == screen.KeyDivide
	on := operatorKey && k.key == operator
	fg := a.color(func(r roles) s.Color {
		switch {
		case on:
			return r.AccentText
		case operatorKey || k.key == screen.KeyBack || k.key == screen.KeyClear:
			return r.Accent
		}
		return r.Text
	})
	el := ui.Row().Key(k.name).Style(s.Width(keySize), s.Height(keySize), s.Radius(capsule), s.Justify(s.Center), s.Align(s.Center),
		s.Pressed(s.Opacity(0.7)), s.RowStart(row), s.ColumnStart(col),
		s.Background(a.color(func(r roles) s.Color {
			if on {
				return r.Accent
			}
			return r.Raised
		}))).Role(ui.RoleButton).Label(k.name).Focusable()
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
