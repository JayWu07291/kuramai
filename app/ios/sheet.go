package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) bottomSheet(title string, close func(), body func()) {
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
					return s.Pad(8, 24, safe.Get().Bottom+16, 24)
				}),
				s.Gap(t.Space(3)),
				ui.Animate(enterExit("slide-in", "slide-out", ui.Transition{Pose: true})),
				s.Enter(s.TranslatePercent(0, 100)), s.Exit(s.TranslatePercent(0, 100)),
			).Role(ui.RoleDialog).Label(title).OnPressOutside(close)
			a.smoothFill(panel, surface, sheetRadius, sheetRadius, 0, 0)
			panel.Children(func() {
				ui.Column().Key("grabber").Style(s.Width(36), s.Height(5), s.Radius(capsule), s.AlignSelf(s.Center),
					s.Background(s.Palette.Border))
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					ui.Text(title).Style(s.FontSize(17), s.FontWeight(s.Semibold))
					ui.Spacer()
					ui.Button("關閉").Style(s.Height(tapTarget), s.Radius(capsule)).OnClick(close)
				})
				ui.ScrollView().Key("body").Style(s.Width(s.Fill), s.Shrink(1), s.MinHeight(0)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(3))).Children(body)
				})
			})
		})
	})
}
