package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const swipeActionWidth = 88

func swipeAction(open *ui.Signal[string], key, label, text string, danger bool, act func()) ui.Element {
	t := ui.Untrack(ui.Current().Theme)
	at := ui.Point{}
	if open.Peek() == key {
		at.X = -swipeActionWidth
	}
	offset := ui.NewSignal(at)
	var row ui.Element
	ui.Box().Key(key).Style(s.Width(s.Fill), s.Position(s.Relative)).Children(func() {
		bg := s.Palette.Accent
		if danger {
			bg = s.Palette.Danger
		}
		ui.Button(text).Key("action").Label(label).Style(
			s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Right(0), s.Width(swipeActionWidth),
			s.Radius(0), s.Background(bg), s.TextColor(s.Palette.AccentText), s.FontSize(t.FontSize),
		).OnClick(func() {
			open.Set("")
			offset.Set(ui.Point{})
			act()
		})
		row = ui.Row().Key("row").Style(s.Width(s.Fill), s.Background(s.Palette.Background)).
			Draggable(offset, ui.DraggableOptions{
				Axis:   s.Horizontal,
				Bounds: &ui.Rect{X: -swipeActionWidth, W: swipeActionWidth},
				Snap:   ui.Nearest(ui.Point{}, ui.Point{X: -swipeActionWidth}),
				OnSettle: func(p ui.Point) {
					switch {
					case p.X < 0:
						open.Set(key)
					case open.Peek() == key:
						open.Set("")
					}
				},
			})
	})
	return row
}
