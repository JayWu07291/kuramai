package main

import (
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const hiddenBalance = "••••"

func (a *app) homeView() {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Key("home").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		a.monthBar()
		ui.Dynamic(func() {
			a.rev.Get()
			if msg := a.state.Home.Error; msg != "" {
				ui.Text(msg).Style(s.TextColor(s.Palette.Danger), s.Padding(0, t.Space(4), t.Space(2)))
			}
			if a.state.PreferencesError != "" {
				ui.Text("設定沒有存下來："+a.state.PreferencesError).Style(s.TextColor(s.Palette.Danger), s.Padding(0, t.Space(4), t.Space(2)))
			}
			a.totals()
		})
		ui.Divider()
		a.monthPages(t)
	})
}

func (a *app) month() string {
	a.rev.Get()
	return a.state.Month
}

func (a *app) monthPages(t *ui.Theme) {
	pg := newPager("a")
	ui.Watch(a.month, func(month, old string) {
		if old == "" {
			return
		}
		next := "a"
		if pg.current.Peek() == "a" {
			next = "b"
		}
		dir := float32(1)
		if month < old {
			dir = -1
		}
		pg.push(next, dir)
	})
	ui.Box().Key("months").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Position(s.Relative)).Children(func() {
		for _, slot := range []string{"a", "b"} {
			pg.page(slot, nil, func() {
				shown := ""
				ui.DynamicOn(func() string {
					if pg.current.Get() == slot {
						shown = a.month()
					}
					return shown
				}, func(month string) {
					ui.ScrollView().Key("list-"+month).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
						pg.whileCurrent(slot, a.rev.Get, func() {
							h := a.state.Home
							if h.Ready && len(h.Days) == 0 {
								ui.Text("這個月還沒有交易").Style(s.TextColor(s.Palette.TextMuted), s.Padding(t.Space(3), t.Space(4)))
							}
							for _, d := range h.Days {
								a.homeDay(d)
							}
						})
						floatClearanceSpace()
					})
				})
			})
		}
	})
}

func (a *app) monthBar() {
	t := ui.Untrack(ui.Current().Theme)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2)), s.Padding(t.Space(3), t.Space(4))).Children(func() {
		ui.Text(func() string {
			a.rev.Get()
			return screen.MonthLabel(a.state.Month)
		}).Style(s.FontSize(28), s.FontWeight(s.Bold))
		ui.Spacer()
		iconButton("重新讀取", refreshIcon).OnClick(func() {
			a.reread()
		})
		iconButton("上個月", previousIcon).OnClick(func() {
			a.showMonth(screen.ShiftMonth(a.state.Month, -1))
		})
		iconButton("下個月", nextIcon).OnClick(func() {
			a.showMonth(screen.ShiftMonth(a.state.Month, 1))
		})
	})
}

func (a *app) totals() {
	t := ui.Current().Theme()
	h := a.state.Home
	if !h.Ready {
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
			a.money(m, 17)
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
	})
}

func (a *app) money(m screen.Money, size float32) {
	color := a.color(func(r roles) s.Color {
		switch m.Tone {
		case screen.ToneIncome:
			return r.Income
		case screen.ToneExpense:
			return r.Expense
		}
		return r.Text
	})
	ui.Text(m.Text).Style(s.FontSize(size), s.TextColor(color), s.SingleLine(true), s.NoShrink(true))
}

func (a *app) homeDay(d screen.HomeDay) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Row().Key("day-"+d.Label).Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(t.Space(3), t.Space(4), t.Space(1))).Children(func() {
		ui.Text(d.Label).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.Spacer()
		if d.Total != nil {
			a.money(*d.Total, 13)
		}
	})
	for _, r := range d.Rows {
		a.homeRow(r)
		ui.Divider().Key("div-" + r.Key)
	}
}

func (a *app) homeRow(r screen.HomeRow) {
	t := ui.Untrack(ui.Current().Theme)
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
		icon, color := categoryIcon(r.Icon), a.swatch(r.Swatch)
		if r.Transfer {
			icon, color = transferIcon, a.color(func(r roles) s.Color { return r.Text })
		}
		ui.Icon(icon).Style(s.FontSize(24), s.TextColor(color), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(t.Space(0.5))).Children(func() {
			ui.Text(r.Title).Style(s.FontSize(17))
			note(r.Detail)
		})
		ui.Column().Style(s.Align(s.End), s.NoShrink(true), s.Gap(t.Space(0.5))).Children(func() {
			a.money(r.Amount, 17)
			note(r.HomeNote)
		})
	})
}
