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

const keyHeight = 44

func calculator(box screen.Calculator, press func(screen.CalcKey), canSave bool, save func()) {
	t := ui.Current().Theme()
	gap := t.Space(1.5)
	ui.Box().Style(s.Columns(s.Repeat(5, s.Fr(1))), s.Gap(gap), s.Width(s.Fill)).Children(func() {
		for row, keys := range calcRows {
			for col, k := range keys {
				calcButton(k, box.Operator(), row+1, col+1).OnClick(func() {
					press(k.key)
				})
			}
		}
		ok := box.OKText()
		ui.PrimaryButton(ok).Key("ok").Style(
			s.Height(2*keyHeight+gap), s.Width(s.Fill), s.FontSize(22),
			s.RowStart(3), s.ColumnStart(5), s.RowSpan(2),
		).Disabled(ok == "OK" && !canSave).OnClick(func() {
			if ok == "OK" {
				save()
			} else {
				press(screen.KeyEquals)
			}
		})
	})
}

func calcButton(k calcKey, operator screen.CalcKey, row, col int) ui.Element {
	pos := s.Of(s.Height(keyHeight), s.Width(s.Fill), s.FontSize(22), s.RowStart(row), s.ColumnStart(col))
	switch k.key {
	case screen.KeyPlus, screen.KeyMinus, screen.KeyTimes, screen.KeyDivide:
		on := k.key == operator
		if on {
			return ui.Button(k.name).Key(k.name).Checked(true).Style(pos, s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))
		}
		return ui.Button(k.name).Key(k.name).Checked(false).Style(pos, s.TextColor(s.Palette.Accent))
	case screen.KeyBack:
		return ui.Button("").Key(k.name).Label(k.name).Style(pos).Children(func() {
			ui.Icon(backspaceIcon).Style(s.FontSize(24), s.TextColor(s.Palette.Accent))
		})
	case screen.KeyClear:
		return ui.Button(k.name).Key(k.name).Style(pos, s.TextColor(s.Palette.Accent))
	}
	return ui.Button(k.name).Key(k.name).Style(pos)
}
