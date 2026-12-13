package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const swipeActionWidth = 72

type swipe struct {
	key, label, text string
	labelFn, textFn  func() string
	icon             *ui.SVG
	iconFn           func() *ui.SVG
	muted, danger    bool
	mutedFn          func() bool
	keepOpen         bool
	line, height     float32
	lineFn           func() float32
	act              func()
}

func (a *app) swipeRow(sw swipe) ui.Element {
	open := a.openSwipe
	at := ui.Point{}
	if open.Peek() == sw.key {
		at.X = -swipeActionWidth
	}
	offset := ui.NewSignal(at)
	shown := ui.NewSignal(at)
	moved := func() bool { return shown.Get().X < 0 }
	ui.Watch(open.Get, func(now, _ string) {
		if now != sw.key && offset.Peek().X < 0 {
			offset.Set(ui.Point{})
		}
	})
	isMuted := func() bool {
		if sw.mutedFn != nil {
			return sw.mutedFn()
		}
		return sw.muted
	}
	lineOf := func() float32 {
		if sw.lineFn != nil {
			return sw.lineFn()
		}
		return sw.line
	}
	var row ui.Element
	height := sw.height
	if height == 0 {
		height = listRow
	}
	ui.Box().Key(sw.key).Style(s.Width(s.Fill), s.Height(height), s.Position(s.Relative), s.NoShrink(true)).Children(func() {
		color := a.color(func(r roles) s.Color {
			switch {
			case sw.danger:
				return r.AccentText
			case isMuted():
				return r.TextMuted
			}
			return r.Text
		})
		fill := raised
		if sw.danger {
			fill = func(r roles) s.Color { return r.Danger }
		}
		actEl := ui.Column().Key("action").Style(
			s.Position(s.Absolute), s.Top(0), s.Bottom(func() s.Length { return s.Px(min(lineOf(), 1)) }), s.Right(0), s.Width(swipeActionWidth),
			s.Justify(s.Center), s.Align(s.Center), s.Gap(4), s.Background(a.color(fill)),
			s.Dynamic(func() s.Attr {
				if moved() {
					return s.Attr{}
				}
				return s.Opacity(0)
			}),
		).Role(ui.RoleButton).Focusable().OnClick(func() {
			if !sw.keepOpen {
				open.Set("")
				offset.Set(ui.Point{})
			}
			sw.act()
		})
		if sw.labelFn != nil {
			actEl.Label(sw.labelFn)
		} else {
			actEl.Label(sw.label)
		}
		actEl.Children(func() {
			if sw.iconFn != nil {
				ui.Icon(sw.iconFn).Style(s.FontSize(20), s.TextColor(color))
			} else {
				ui.Icon(sw.icon).Style(s.FontSize(20), s.TextColor(color))
			}
			switch {
			case sw.textFn != nil:
				ui.Show(func() bool { return sw.textFn() != "" }, func() {
					ui.Text(sw.textFn).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(color))
				})
			case sw.text != "":
				ui.Text(sw.text).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(color))
			}
		})
		row = ui.Row().Key("row").Style(s.Background(a.color(func(r roles) s.Color {
			if moved() {
				return r.Surface
			}
			return s.Transparent
		}))).Draggable(offset, ui.DraggableOptions{
			Axis:   s.Horizontal,
			Shown:  shown,
			Bounds: &ui.Rect{X: -swipeActionWidth, W: swipeActionWidth},
			Snap:   ui.Nearest(ui.Point{}, ui.Point{X: -swipeActionWidth}),
			OnSettle: func(p ui.Point) {
				switch {
				case p.X < 0:
					open.Set(sw.key)
				case open.Peek() == sw.key:
					open.Set("")
				}
			},
		})
		if sw.lineFn != nil {
			ui.Show(func() bool { return sw.lineFn() > 0 }, func() {
				ui.Row().Style(s.Position(s.Absolute), s.Left(func() s.Length { return s.Px(sw.lineFn()) }), s.Right(16), s.Bottom(0), s.Height(1), s.Background(s.Palette.Border))
			})
		} else if sw.line > 0 {
			hairline(sw.line)
		}
	})
	return row
}
