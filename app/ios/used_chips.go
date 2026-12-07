package main

import (
	"math"

	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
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

func (u usedChips) draw() {
	c := ui.Current()
	t := c.Theme()
	size := c.Size()
	safe := c.SafeArea()
	gap := t.Space(2)
	moreWidth := chipWidth(t, "更多")
	ui.Dynamic(func() {
		shown := fitChips(t, size.Get().Width, safe.Get(), u.choices, moreWidth+gap, gap)
		ui.Row().Style(s.Width(s.Fill), s.Gap(gap), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(gap)).Children(func() {
				for _, choice := range u.choices[:shown] {
					on := ui.NewSignal(u.chosen(choice.ID))
					ui.Toggle(on, choice.Name).Key(choice.ID).Label(u.prefix+choice.Name).
						Style(s.Width(chipWidth(t, choice.Name)), s.Height(44), s.NoShrink(true)).
						OnChange(func() { u.choose(choice.ID, on.Peek()) })
				}
			})
			ui.Button("更多").Label(u.moreName).Style(s.Width(moreWidth), s.Height(44), s.NoShrink(true)).OnClick(u.more)
		})
	})
}

func chipWidth(t *ui.Theme, name string) float32 {
	w := ui.ShapeText(name, s.FontSize(t.FontSize), 0).Width
	return max(44, float32(math.Ceil(float64(w)))+2*t.Space(3.5)+2)
}

func fitChips(t *ui.Theme, width float32, insets ui.Insets, choices []screen.Choice, reserved, gap float32) int {
	room := width - insets.Left - insets.Right - 2*t.Space(4) - reserved
	for i, choice := range choices {
		room -= chipWidth(t, choice.Name) + gap
		if room < -gap {
			return i
		}
	}
	return len(choices)
}
