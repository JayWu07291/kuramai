package main

import (
	"github.com/JayWu07291/kuramai/screen"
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

func calculator(c *ui.Context, box screen.Calculator, press func(screen.CalcKey), canSave bool, save func()) {
	t := c.Theme()
	gap := t.Space(1.5)
	ui.Grid(c).Columns(5).Gap(gap).FillWidth().Children(func() {
		for row, keys := range calcRows {
			for col, k := range keys {
				if calcButton(c.Key(k.name), k, box.Operator()).RowStart(row + 1).ColumnStart(col + 1).Clicked() {
					press(k.key)
				}
			}
		}
		ok := box.OKText()
		if ui.PrimaryButton(c.Key("ok"), ok).Height(2*keyHeight + gap).FillWidth().FontSize(22).RowStart(3).ColumnStart(5).RowSpan(2).
			Disabled(ok == "OK" && !canSave).Clicked() {
			if ok == "OK" {
				save()
			} else {
				press(screen.KeyEquals)
			}
		}
	})
}

func calcButton(c *ui.Context, k calcKey, operator screen.CalcKey) ui.Element {
	t := c.Theme()
	switch k.key {
	case screen.KeyPlus, screen.KeyMinus, screen.KeyTimes, screen.KeyDivide:
		on := k.key == operator
		b := ui.Button(c, k.name).Checked(on).Height(keyHeight).FillWidth().FontSize(22)
		if on {
			return b.Background(t.Accent).TextColor(t.AccentText)
		}
		return b.TextColor(t.Accent)
	case screen.KeyBack:
		return ui.Button(c, "").Label(k.name).Height(keyHeight).FillWidth().Children(func() {
			ui.Icon(c, backspaceIcon).FontSize(24).TextColor(t.Accent)
		})
	case screen.KeyClear:
		return ui.Button(c, k.name).Height(keyHeight).FillWidth().FontSize(22).TextColor(t.Accent)
	}
	return ui.Button(c, k.name).Height(keyHeight).FillWidth().FontSize(22)
}
