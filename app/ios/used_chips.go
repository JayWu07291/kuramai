package main

import (
	"math"

	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

type usedChips struct {
	choices  []screen.Choice
	prefix   string
	moreName string
	chosen   func(id string) bool
	choose   func(id string, on bool)
	more     func()
}

func (u usedChips) draw(c *ui.Context) {
	t := c.Theme()
	gap := t.Space(2)
	moreWidth := chipWidth(c, "更多")
	shown := fitChips(c, u.choices, moreWidth+gap, gap)
	ui.Row(c).FillWidth().Gap(gap).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Grow(1).MinWidth(0).Gap(gap).Children(func() {
			for _, choice := range u.choices[:shown] {
				k := c.Key(choice.ID)
				on := u.chosen(choice.ID)
				if ui.Toggle(k, &on, choice.Name).Label(u.prefix + choice.Name).Width(chipWidth(c, choice.Name)).Height(44).Shrink(0).Changed() {
					u.choose(choice.ID, on)
				}
			}
		})
		if ui.Button(c, "更多").Label(u.moreName).Width(moreWidth).Height(44).Shrink(0).Clicked() {
			u.more()
		}
	})
}

func chipWidth(c *ui.Context, name string) float32 {
	t := c.Theme()
	w, _ := c.MeasureText(0, ui.Span{Text: name, Size: t.FontSize})
	return max(44, float32(math.Ceil(float64(w)))+2*t.Space(3.5)+2)
}

func fitChips(c *ui.Context, choices []screen.Choice, reserved, gap float32) int {
	t := c.Theme()
	w, _ := c.Size()
	_, right, _, left := c.SafeArea()
	room := w - left - right - 2*t.Space(4) - reserved
	for i, choice := range choices {
		room -= chipWidth(c, choice.Name) + gap
		if room < -gap {
			return i
		}
	}
	return len(choices)
}
