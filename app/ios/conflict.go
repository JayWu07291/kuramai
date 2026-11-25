package main

import (
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

func (a *app) conflictView(c *ui.Context, k screen.Conflict) {
	t := c.Theme()
	ui.Column(c).Fill().Children(func() {
		ui.Column(c).FillWidth().Gap(t.Space(1)).Padding(t.Space(3), t.Space(4)).Children(func() {
			ui.Text(c, "衝突").FontSize(28).Bold()
			ui.Text(c, k.Title).FontSize(17)
			ui.Text(c, "別台也改了這筆交易。選 1 個版本保留。").FontSize(13).TextColor(t.TextMuted)
			if k.Remaining != "" {
				ui.Text(c, k.Remaining).FontSize(13).TextColor(t.TextMuted)
			}
		})
		ui.Divider(c)
		ui.Scroll(c.Key("fields")).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
			ui.Row(c).FillWidth().Gap(t.Space(3)).Padding(t.Space(2), t.Space(4)).Children(func() {
				ui.Text(c, "這台").FontSize(13).Bold().Grow(1).Basis(0)
				ui.Text(c, "別台").FontSize(13).Bold().Grow(1).Basis(0)
			})
			if k.MineNote != "" || k.TheirsNote != "" {
				ui.Row(c.Key("notes")).FillWidth().Gap(t.Space(3)).Padding(t.Space(2), t.Space(4)).Children(func() {
					ui.Text(c, k.MineNote).TextColor(t.Danger).Grow(1).Basis(0)
					ui.Text(c, k.TheirsNote).TextColor(t.Danger).Grow(1).Basis(0)
				})
			}
			for _, f := range k.Fields {
				conflictField(c.Key(f.Label), f)
			}
		})
		ui.Divider(c)
		ui.Column(c).FillWidth().Gap(t.Space(2)).Padding(t.Space(2), t.Space(4)).Children(func() {
			if ui.PrimaryButton(c, "保留這台的版本").Height(44).FillWidth().Disabled(!k.CanKeepMine).Clicked() {
				a.keepMine()
			}
			if ui.Button(c, "保留別台的版本").Height(44).FillWidth().Clicked() {
				a.state.KeepTheirs()
			}
		})
	})
}

func conflictField(c *ui.Context, f screen.ConflictField) {
	t := c.Theme()
	label, color := f.Label, t.TextMuted
	if f.Differs {
		label, color = f.Label+"・不同", t.Accent
	}
	ui.Column(c).FillWidth().Gap(t.Space(0.5)).Padding(t.Space(2), t.Space(4)).Children(func() {
		ui.Text(c, label).FontSize(13).TextColor(color)
		ui.Row(c).FillWidth().Gap(t.Space(3)).Children(func() {
			for _, v := range []string{f.Mine, f.Theirs} {
				text := ui.Text(c, v).FontSize(17).Grow(1).Basis(0).MinWidth(0)
				if f.Differs {
					text.Bold()
				}
			}
		})
	})
	ui.Divider(c)
}
