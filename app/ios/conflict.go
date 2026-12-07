package main

import (
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) conflictView() {
	t := ui.Current().Theme()
	ui.Dynamic(func() {
		a.rev.Get()
		k, ok := a.state.Conflict()
		if !ok {
			return
		}
		ui.Column().Key("conflict").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(1)), s.Padding(t.Space(3), t.Space(4))).Children(func() {
				ui.Text("衝突").Style(s.FontSize(28), s.FontWeight(s.Bold))
				ui.Text(k.Title).Style(s.FontSize(17))
				ui.Text("別台也改了這筆交易。選 1 個版本保留。").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				if k.Remaining != "" {
					ui.Text(k.Remaining).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				}
			})
			ui.Divider()
			ui.ScrollView().Key("fields").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(3)), s.Padding(t.Space(2), t.Space(4))).Children(func() {
					ui.Text("這台").Style(s.FontSize(13), s.FontWeight(s.Bold), s.Grow(1), s.Basis(0))
					ui.Text("別台").Style(s.FontSize(13), s.FontWeight(s.Bold), s.Grow(1), s.Basis(0))
				})
				if k.MineNote != "" || k.TheirsNote != "" {
					ui.Row().Key("notes").Style(s.Width(s.Fill), s.Gap(t.Space(3)), s.Padding(t.Space(2), t.Space(4))).Children(func() {
						ui.Text(k.MineNote).Style(s.TextColor(s.Palette.Danger), s.Grow(1), s.Basis(0))
						ui.Text(k.TheirsNote).Style(s.TextColor(s.Palette.Danger), s.Grow(1), s.Basis(0))
					})
				}
				for _, f := range k.Fields {
					conflictField(f)
				}
			})
			ui.Divider()
			ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(2)), s.Padding(t.Space(2), t.Space(4))).Children(func() {
				ui.PrimaryButton("保留這台的版本").Style(s.Height(44), s.Width(s.Fill)).Disabled(!k.CanKeepMine).OnClick(func() {
					a.keepMine()
				})
				ui.Button("保留別台的版本").Style(s.Height(44), s.Width(s.Fill)).OnClick(func() {
					a.state.KeepTheirs()
					a.bump()
				})
			})
		})
	})
}

func conflictField(f screen.ConflictField) {
	t := ui.Current().Theme()
	label, color := f.Label, s.Palette.TextMuted
	if f.Differs {
		label, color = f.Label+"・不同", s.Palette.Accent
	}
	ui.Column().Key(f.Label).Style(s.Width(s.Fill), s.Gap(t.Space(0.5)), s.Padding(t.Space(2), t.Space(4))).Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.TextColor(color))
		ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(3))).Children(func() {
			for _, v := range []string{f.Mine, f.Theirs} {
				if f.Differs {
					ui.Text(v).Style(s.FontSize(17), s.FontWeight(s.Bold), s.Grow(1), s.Basis(0), s.MinWidth(0))
				} else {
					ui.Text(v).Style(s.FontSize(17), s.Grow(1), s.Basis(0), s.MinWidth(0))
				}
			}
		})
	})
	ui.Divider()
}
