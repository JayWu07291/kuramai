package main

import (
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

const hiddenBalance = "••••"

func (a *app) homeView(c *ui.Context) {
	t := c.Theme()
	if a.state.Home.NeedsRead() {
		a.readHome()
	}
	p := a.state.Home
	ui.Column(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
		a.monthBar(c)
		readError(c, p.Error, p.Loaded)
		if a.state.PreferencesError != "" {
			ui.Text(c, "設定沒有存下來："+a.state.PreferencesError).TextColor(t.Danger).Padding(0, t.Space(4), t.Space(2))
		}
		a.totals(c)
		ui.Divider(c)
		ui.Scroll(c.Key("list-" + a.state.Month)).Fill().Children(func() {
			for _, o := range a.state.Failed() {
				a.failedEntry(c.Key(o), o)
			}
			if p.Loaded && len(p.Content.Days) == 0 {
				ui.Text(c, "這個月還沒有交易").TextColor(t.TextMuted).Padding(t.Space(3), t.Space(4))
			}
			for _, d := range p.Content.Days {
				a.homeDay(c.Key(d.Date), d)
			}
		})
		ui.Column(c).FillWidth().Padding(t.Space(2), t.Space(4)).Children(func() {
			if ui.PrimaryButton(c, "記一筆").Height(44).FillWidth().Clicked() {
				a.state.OpenEntry(a.sync.Today())
			}
		})
	})
}

func (a *app) failedEntry(c *ui.Context, o *screen.Outgoing) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(t.Space(2)).Padding(t.Space(3), t.Space(4)).Children(func() {
		title := "送出失敗："
		switch {
		case o.Unconfirmed && o.Delete:
			title = "不知道有沒有刪除："
		case o.Unconfirmed:
			title = "不知道有沒有存到："
		case o.Delete:
			title = "沒有刪除："
		}
		ui.Text(c, title+o.Title).TextColor(t.Danger)
		ui.Text(c, o.Error).FontSize(13).TextColor(t.Danger)
		ui.Row(c).Gap(t.Space(2)).Children(func() {
			if ui.Button(c, "重試").Height(44).Clicked() {
				a.sendAgain(o)
			}
			if !o.Unconfirmed && !o.Delete && ui.Button(c, "修改").Height(44).Clicked() {
				a.state.EditFailed(o)
			}
			if ui.Button(c, "丟棄").Height(44).TextColor(t.Danger).Clicked() {
				a.dropFailed(o)
			}
		})
	})
}

func (a *app) monthBar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Padding(t.Space(3), t.Space(4)).Children(func() {
		ui.Text(c, screen.MonthLabel(a.state.Month)).FontSize(28).Bold()
		ui.Spacer(c)
		if a.state.Home.Loading {
			ui.Spinner(c).Label("讀取中")
		} else if iconButton(c, "重新讀取", refreshIcon).Clicked() {
			a.rereadHome()
		}
		if iconButton(c, "上個月", previousIcon).Clicked() {
			a.state.ShowMonth(screen.ShiftMonth(a.state.Month, -1))
		}
		if iconButton(c, "下個月", nextIcon).Clicked() {
			a.state.ShowMonth(screen.ShiftMonth(a.state.Month, 1))
		}
	})
}

func (a *app) totals(c *ui.Context) {
	t := c.Theme()
	h := a.state.Home.Content
	if !a.state.Home.Loaded {
		unknown := screen.Money{Text: screen.Unknown}
		h.Expense, h.Income, h.Balance = unknown, unknown, unknown
	}
	if a.state.Preferences.HideBalance {
		h.Balance = screen.Money{Text: hiddenBalance}
	}
	line := func(c *ui.Context, label string, m screen.Money, trailing func()) {
		ui.Row(c).FillWidth().Height(44).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			ui.Text(c, label).FontSize(17)
			trailing()
			ui.Spacer(c)
			money(c, m, 17)
		})
	}
	ui.Column(c).FillWidth().Padding(0, t.Space(4), t.Space(2)).Children(func() {
		line(c.Key("expense"), "月支出", h.Expense, func() {})
		line(c.Key("income"), "月收入", h.Income, func() {})
		k := c.Key("balance")
		line(k, "結餘", h.Balance, func() {
			label, icon := "隱藏結餘", eyeIcon
			if a.state.Preferences.HideBalance {
				label, icon = "顯示結餘", eyeOffIcon
			}
			if iconButton(k, label, icon).Clicked() {
				a.toggleBalance()
			}
		})
		if h.QueuedNote != "" {
			ui.Text(c, h.QueuedNote).FontSize(13).TextColor(t.TextMuted)
		}
	})
}

func money(c *ui.Context, m screen.Money, size float32) {
	t := c.Theme()
	color := t.Text
	switch m.Tone {
	case screen.ToneIncome:
		color = t.Success
	case screen.ToneExpense:
		color = t.Danger
	}
	ui.Text(c, m.Text).FontSize(size).TextColor(color).SingleLine().Shrink(0)
}

func (a *app) homeDay(c *ui.Context, d screen.HomeDay) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(t.Space(3), t.Space(4), t.Space(1)).Children(func() {
		ui.Text(c, d.Label).FontSize(13).TextColor(t.TextMuted)
		ui.Spacer(c)
		if d.Total != nil {
			money(c, *d.Total, 13)
		}
	})
	for _, r := range d.Rows {
		k := c.Key(r.Key)
		a.homeRow(k, r)
		ui.Divider(k)
	}
}

func (a *app) homeRow(c *ui.Context, r screen.HomeRow) {
	t := c.Theme()
	note := func(text string) {
		if text != "" {
			ui.Text(c, text).FontSize(13).TextColor(t.TextMuted)
		}
	}
	row := ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(3)).Padding(t.Space(3), t.Space(4))
	if r.TxID != "" {
		row = row.OnClick(func() { a.state.OpenTransaction(r.TxID) })
	}
	row.Children(func() {
		icon, color := categoryIcon(r.Icon), colorOf(t, r.Color)
		if r.Transfer {
			icon, color = transferIcon, t.Text
		}
		ui.Icon(c, icon).FontSize(24).TextColor(color).Shrink(0)
		ui.Column(c).Grow(1).MinWidth(0).Gap(t.Space(0.5)).Children(func() {
			ui.Text(c, r.Title).FontSize(17)
			note(r.Detail)
		})
		ui.Column(c).AlignItems(ui.End).Shrink(0).Gap(t.Space(0.5)).Children(func() {
			money(c, r.Amount, 17)
			note(r.HomeNote)
			if r.Queued {
				note("排隊中")
			}
		})
	})
}
