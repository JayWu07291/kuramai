package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func bottomSheet(title string, close func(), body func()) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	safe := c.SafeArea()
	size := c.Size()
	ui.Overlay(func() {
		back := ui.Column().Style(
			s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
			s.Justify(s.End), s.Background(s.RGBA(0, 0, 0, 0.3)),
		).Modal().OverlayShortcut(0, ui.KeyEscape, close)
		back.Children(func() {
			panel := ui.Column().Style(
				s.Width(s.Fill),
				s.MaxHeight(func() s.Length {
					in := safe.Get()
					return s.Px(size.Get().Height - in.Top - in.Bottom - t.Space(10))
				}),
				s.Margin(func() s.Edges {
					return s.Pad(0, 0, safe.Get().Bottom, 0)
				}),
				s.Gap(t.Space(3)),
				s.Padding(t.Space(3), t.Space(4), t.Space(4)),
				s.Radius(t.Radius),
				s.Background(s.Palette.Background),
			).Role(ui.RoleDialog).Label(title).OnPressOutside(close)
			panel.Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					ui.Text(title).Style(s.FontSize(17), s.FontWeight(s.Bold))
					ui.Spacer()
					ui.Button("關閉").Style(s.Height(44)).OnClick(close)
				})
				ui.ScrollView().Key("body").Style(s.Width(s.Fill), s.Shrink(1), s.MinHeight(0)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(3))).Children(body)
				})
			})
		})
	})
}
