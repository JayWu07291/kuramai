package main

import "github.com/egoist/mygo/ui"

func bottomSheet(c *ui.Context, title string, close func(), body func()) {
	t := c.Theme()
	top, _, bottom, _ := c.SafeArea()
	_, h := c.Size()
	ui.Overlay(c, func() {
		back := ui.Column(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Justify(ui.End).Background(ui.RGBA(0, 0, 0, 0.3)).Modal()
		back.Children(func() {
			panel := ui.Column(c).FillWidth().MaxHeight(h-top-bottom-t.Space(10)).Margin(0, 0, bottom, 0).Gap(t.Space(3)).
				Padding(t.Space(3), t.Space(4), t.Space(4)).Radius(t.Radius).Background(t.Background).
				Role(ui.RoleDialog).Label(title)
			panel.Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
					ui.Text(c, title).FontSize(17).Bold()
					ui.Spacer(c)
					if ui.Button(c, "關閉").Height(44).Clicked() {
						close()
					}
				})
				ui.Scroll(c.Key("body")).FillWidth().Shrink(1).MinHeight(0).Children(func() {
					ui.Column(c).FillWidth().Gap(t.Space(3)).Children(body)
				})
			})
			if panel.PressedOutside() || back.OverlayShortcut(0, ui.KeyEscape) {
				close()
			}
		})
	})
}
