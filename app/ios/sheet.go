package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type sheetSpec struct {
	title    string
	close    func()
	trailing func()
	body     func()
	footer   func()
}

func (a *app) bottomSheet(title string, close func(), body func()) {
	a.bottomSheetOf(sheetSpec{title: title, close: close, body: body})
}

func (a *app) bottomSheetOf(spec sheetSpec) {
	title, close, body := spec.title, spec.close, spec.body
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	safe := c.SafeArea()
	size := c.Size()
	ui.Overlay(func() {
		back := ui.Column().Style(
			s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
			s.Justify(s.End), s.Background(s.RGBA(0, 0, 0, 0.4)),
			ui.Animate(enterExit("slide-in", "slide-out", ui.Transition{Opacity: true})), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)),
		).Modal().OverlayShortcut(0, ui.KeyEscape, close)
		back.Children(func() {
			panel := ui.Column().Style(
				s.Width(s.Fill),
				s.MaxHeight(func() s.Length {
					in := safe.Get()
					return s.Px(size.Get().Height - in.Top - t.Space(10))
				}),
				s.Padding(func() s.Edges {
					return s.Pad(8, pageX, max(safe.Get().Bottom, 16), pageX)
				}),
				s.Gap(12),
				ui.Animate(enterExit("slide-in", "slide-out", ui.Transition{Pose: true})),
				s.Enter(s.TranslatePercent(0, 100)), s.Exit(s.TranslatePercent(0, 100)),
			).Role(ui.RoleDialog).Label(title).OnPressOutside(close)
			a.dragToDismiss(panel, close)
			a.rounded(panel, surface, sheetRadius, sheetRadius, 0, 0)
			panel.Children(func() {
				a.roundedBox(ui.Row().Key("grabber").Style(s.Width(36), s.Height(5), s.AlignSelf(s.Center)), func(r roles) s.Color { return r.TextMuted }, nil, capsule)
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					ui.Text(title).Style(s.Grow(1), s.FontSize(17), s.FontWeight(s.Semibold))
					if spec.trailing != nil {
						spec.trailing()
					}
					a.bareIcon("關閉", closeIcon, 22, nil, close)
				})
				ui.ScrollView().Scrollbars(false).Key("body").Style(s.Width(s.Fill), s.Shrink(1), s.MinHeight(0)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(3))).Children(body)
				})
				if spec.footer != nil {
					ui.Column().Key("footer").Style(s.Width(s.Fill), s.NoShrink(true)).Children(spec.footer)
				}
			})
		})
	})
}

const dragDismiss = 80

func (a *app) dragToDismiss(el ui.Element, dismiss func()) {
	offset := ui.NewSignal(ui.Point{})
	shown := ui.NewSignal(ui.Point{})
	past := false
	ui.Watch(shown.Get, func(p, _ ui.Point) {
		if over := p.Y > dragDismiss; over != past {
			past = over
			a.platform.Haptic(HapticLight)
		}
	})
	el.Draggable(offset, ui.DraggableOptions{Axis: s.Vertical, Shown: shown, Bounds: &ui.Rect{H: dragDismiss * 8}, Snap: func(p ui.Point) ui.Point {
		if p.Y > dragDismiss {
			return ui.Point{Y: dragDismiss * 8}
		}
		return ui.Point{}
	}, OnSettle: func(p ui.Point) {
		if p.Y > 0 {
			dismiss()
		}
	}})
}
