package main

import (
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const hiddenBalance = "••••"

func (a *app) homeView() {
	t := ui.Current().Theme()
	ui.Watch(a.rev.Get, func(_, _ int) {
		if a.state.Home.NeedsRead() {
			a.readHome()
			a.bump()
		}
	})
	ui.Column().Key("home").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		a.monthBar()
		ui.Dynamic(func() {
			a.rev.Get()
			p := a.state.Home
			readError(p.Error, p.Loaded)
			if a.state.PreferencesError != "" {
				ui.Text("設定沒有存下來："+a.state.PreferencesError).Style(s.TextColor(s.Palette.Danger), s.Padding(0, t.Space(4), t.Space(2)))
			}
			a.totals()
		})
		ui.Divider()
		ui.DynamicOn(func() string {
			a.rev.Get()
			return a.state.Month
		}, func(month string) {
			ui.ScrollView().Key("list-"+month).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Dynamic(func() {
					a.rev.Get()
					p := a.state.Home
					for _, o := range a.state.Failed() {
						a.failedEntry(o)
					}
					if p.Loaded && len(p.Content.Days) == 0 {
						ui.Text("這個月還沒有交易").Style(s.TextColor(s.Palette.TextMuted), s.Padding(t.Space(3), t.Space(4)))
					}
					for _, d := range p.Content.Days {
						a.homeDay(d)
					}
				})
			})
		})
		ui.Column().Style(s.Width(s.Fill), s.Padding(t.Space(2), t.Space(4))).Children(func() {
			ui.PrimaryButton("記一筆").Style(s.Height(44), s.Width(s.Fill)).OnClick(func() {
				a.state.OpenEntry(a.sync.Today())
				a.bump()
			})
		})
	})
}

func (a *app) failedEntry(o *screen.Outgoing) {
	t := ui.Current().Theme()
	ui.Column().Key(o).Style(s.Width(s.Fill), s.Gap(t.Space(2)), s.Padding(t.Space(3), t.Space(4))).Children(func() {
		title := "送出失敗："
		switch {
		case o.Unconfirmed && o.Delete:
			title = "不知道有沒有刪除："
		case o.Unconfirmed:
			title = "不知道有沒有存到："
		case o.Delete:
			title = "沒有刪除："
		}
		ui.Text(title + o.Title).Style(s.TextColor(s.Palette.Danger))
		ui.Text(o.Error).Style(s.FontSize(13), s.TextColor(s.Palette.Danger))
		ui.Row().Style(s.Gap(t.Space(2))).Children(func() {
			ui.Button("重試").Style(s.Height(44)).OnClick(func() {
				a.sendAgain(o)
			})
			if !o.Unconfirmed && !o.Delete {
				ui.Button("修改").Style(s.Height(44)).OnClick(func() {
					a.state.EditFailed(o)
					a.bump()
				})
			}
			ui.Button("丟棄").Style(s.Height(44), s.TextColor(s.Palette.Danger)).OnClick(func() {
				a.dropFailed(o)
			})
		})
	})
}

func (a *app) monthBar() {
	t := ui.Current().Theme()
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2)), s.Padding(t.Space(3), t.Space(4))).Children(func() {
		ui.Text(func() string {
			a.rev.Get()
			return screen.MonthLabel(a.state.Month)
		}).Style(s.FontSize(28), s.FontWeight(s.Bold))
		ui.Spacer()
		ui.Show(func() bool {
			a.rev.Get()
			return a.state.Home.Loading
		}, func() {
			ui.Spinner().Label("讀取中")
		}, func() {
			iconButton("重新讀取", refreshIcon).OnClick(func() {
				a.rereadHome()
			})
		})
		iconButton("上個月", previousIcon).OnClick(func() {
			a.state.ShowMonth(screen.ShiftMonth(a.state.Month, -1))
			a.bump()
		})
		iconButton("下個月", nextIcon).OnClick(func() {
			a.state.ShowMonth(screen.ShiftMonth(a.state.Month, 1))
			a.bump()
		})
	})
}

func (a *app) totals() {
	t := ui.Current().Theme()
	h := a.state.Home.Content
	if !a.state.Home.Loaded {
		unknown := screen.Money{Text: screen.Unknown}
		h.Expense, h.Income, h.Balance = unknown, unknown, unknown
	}
	if a.state.Preferences.HideBalance {
		h.Balance = screen.Money{Text: hiddenBalance}
	}
	line := func(key, label string, m screen.Money, trailing func()) {
		ui.Row().Key(key).Style(s.Width(s.Fill), s.Height(44), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
			ui.Text(label).Style(s.FontSize(17))
			trailing()
			ui.Spacer()
			money(m, 17)
		})
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(0, t.Space(4), t.Space(2))).Children(func() {
		line("expense", "月支出", h.Expense, func() {})
		line("income", "月收入", h.Income, func() {})
		line("balance", "結餘", h.Balance, func() {
			label, icon := "隱藏結餘", eyeIcon
			if a.state.Preferences.HideBalance {
				label, icon = "顯示結餘", eyeOffIcon
			}
			iconButton(label, icon).Key("toggle-balance").OnClick(func() {
				a.toggleBalance()
			})
		})
		if h.QueuedNote != "" {
			ui.Text(h.QueuedNote).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		}
	})
}

func money(m screen.Money, size float32) {
	color := s.Palette.Text
	switch m.Tone {
	case screen.ToneIncome:
		color = s.Palette.Success
	case screen.ToneExpense:
		color = s.Palette.Danger
	}
	ui.Text(m.Text).Style(s.FontSize(size), s.TextColor(color), s.SingleLine(true), s.NoShrink(true))
}

func (a *app) homeDay(d screen.HomeDay) {
	t := ui.Current().Theme()
	ui.Row().Key("day-"+d.Label).Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(t.Space(3), t.Space(4), t.Space(1))).Children(func() {
		ui.Text(d.Label).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.Spacer()
		if d.Total != nil {
			money(*d.Total, 13)
		}
	})
	for _, r := range d.Rows {
		a.homeRow(r)
		ui.Divider().Key("div-" + r.Key)
	}
}

func (a *app) homeRow(r screen.HomeRow) {
	t := ui.Current().Theme()
	note := func(text string) {
		if text != "" {
			ui.Text(text).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		}
	}
	row := ui.Row().Key(r.Key).Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3)), s.Padding(t.Space(3), t.Space(4)))
	if r.TxID != "" {
		row = row.OnClick(func() {
			a.state.OpenTransaction(r.TxID)
			a.bump()
		})
	}
	row.Children(func() {
		icon, color := categoryIcon(r.Icon), colorOf(t, r.Color)
		if r.Transfer {
			icon, color = transferIcon, s.Palette.Text
		}
		ui.Icon(icon).Style(s.FontSize(24), s.TextColor(color), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(t.Space(0.5))).Children(func() {
			ui.Text(r.Title).Style(s.FontSize(17))
			note(r.Detail)
		})
		ui.Column().Style(s.Align(s.End), s.NoShrink(true), s.Gap(t.Space(0.5))).Children(func() {
			money(r.Amount, 17)
			note(r.HomeNote)
			if r.Queued {
				note("排隊中")
			}
		})
	})
}
