package main

import (
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

func (a *app) accountsView(c *ui.Context) {
	t := c.Theme()
	if a.state.Accounts.NeedsRead() {
		a.readAccounts()
	}
	p := a.state.Accounts
	ui.Column(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(t.Space(3), t.Space(4)).Children(func() {
			ui.Text(c, "帳戶").FontSize(28).Bold()
			ui.Spacer(c)
			if p.Loading {
				ui.Spinner(c).Label("讀取中")
			} else if iconButton(c.Key("reread"), "重新讀取", refreshIcon).Clicked() {
				a.rereadAccounts()
			}
			if iconButton(c.Key("add"), "新增付款帳戶", addIcon).Disabled(!a.state.CanChangeAccounts()).Clicked() {
				a.openAccountForm("")
			}
		})
		readError(c, p.Error, p.Loaded)
		offlineNote(c, a.state.CanChangeAccounts(), "離線中：修改帳戶需要連線")
		if p.Content.QueuedNote != "" {
			ui.Text(c, p.Content.QueuedNote).FontSize(13).TextColor(t.TextMuted).Padding(0, t.Space(4), t.Space(2))
		}
		ui.Scroll(c.Key("list")).Fill().Children(func() {
			a.accountRows(c.Key("active"), p.Content.Active)
			if len(p.Content.Archived) > 0 {
				ui.Text(c, "已封存").FontSize(13).TextColor(t.TextMuted).Padding(t.Space(4), t.Space(4), t.Space(1))
				a.accountRows(c.Key("archived"), p.Content.Archived)
			}
		})
	})
}

func offlineNote(c *ui.Context, online bool, text string) {
	if !online {
		t := c.Theme()
		ui.Text(c, text).FontSize(13).TextColor(t.TextMuted).Padding(0, t.Space(4), t.Space(2))
	}
}

func (a *app) accountRows(c *ui.Context, rows []screen.AccountRow) {
	t := c.Theme()
	for _, r := range rows {
		k := c.Key(r.ID)
		ui.Row(k).FillWidth().AlignItems(ui.Center).Padding(t.Space(3), t.Space(4)).Gap(t.Space(3)).
			Role(ui.RoleButton).Label(r.Name).Focusable().OnClick(func() { a.openAccountForm(r.ID) }).Children(func() {
			ui.Icon(k, categoryIcon(r.Icon)).FontSize(24).TextColor(t.TextMuted).Shrink(0)
			ui.Column(k).Grow(1).Basis(0).MinWidth(0).Gap(t.Space(0.5)).Children(func() {
				ui.Text(k, r.Name).FontSize(17)
				if detail := r.Opening + r.FxCost; detail != "" {
					ui.Text(k, detail).FontSize(13).TextColor(t.TextMuted)
				}
			})
			ui.Column(k).AlignItems(ui.End).Gap(t.Space(0.5)).Shrink(0).Children(func() {
				ui.Text(k, r.Balance).FontSize(17).SingleLine()
				if r.Orig != "" {
					ui.Text(k, r.Orig).FontSize(13).TextColor(t.TextMuted).SingleLine()
				}
			})
			ui.Icon(k, nextIcon).FontSize(17).TextColor(t.TextMuted).Shrink(0)
		})
		ui.Divider(k)
	}
}

func (a *app) openAccountForm(id string) {
	a.state.CloseAccountForms()
	a.formAccount = id
	a.state.OpenAccountForm(id)
}

func (a *app) accountSheets(c *ui.Context) {
	s := &a.state
	if s.CashCount == nil {
		a.askingCountDelete = false
	}
	switch {
	case s.CashCount != nil:
		f := s.CashCount
		if trial, ok := s.CashCountWanted(); ok {
			a.tryCashCount(trial)
		}
		closeCount := func() {
			if !a.askingCountDelete {
				s.CloseAccountForms()
			}
		}
		bottomSheet(c, "現金盤點", closeCount, func() { a.cashCountForm(c, f) })
		a.countDeleteDialog(c.Key("asking"))
	case s.OpeningForm != nil:
		f := s.OpeningForm
		bottomSheet(c, "期初餘額", s.CloseAccountForms, func() { a.openingForm(c, f) })
	case s.AccountForm != nil:
		f := s.AccountForm
		title := "新增付款帳戶"
		if f.Editing() {
			title = "帳戶設定"
		}
		bottomSheet(c, title, s.CloseAccountForms, func() { a.accountForm(c, f) })
	}
}

func (a *app) accountForm(c *ui.Context, f *screen.AccountForm) {
	t := c.Theme()
	online := a.state.CanChangeAccounts()
	sending := f.Change.State == screen.ChangeSending
	nameField(c.Key("name"), &f.Name)
	if !f.Editing() {
		kinds := []screen.Choice{{ID: "bank", Name: "銀行帳戶"}, {ID: "cash", Name: "現金"}}
		chips(c.Key("kind"), "種類", kinds, func(id string) bool { return (id == "cash") == f.IsCash }, func(id string) { f.ChooseCash(id == "cash") }, nil)
		ui.Text(c, rules.MethodRule(f.IsCash)).FontSize(13).TextColor(t.TextMuted)
		var currencies []screen.Choice
		for _, code := range f.Currencies() {
			currencies = append(currencies, screen.Choice{ID: code, Name: code})
		}
		chips(c.Key("currency"), "幣別", currencies, func(id string) bool { return id == f.Currency }, f.ChooseCurrency, nil)
		ui.Text(c, "幣別建立後不能修改").FontSize(13).TextColor(t.TextMuted)
	} else {
		ui.Text(c, "幣別 "+f.Currency).TextColor(t.TextMuted)
		if f.Opening != "" {
			ui.Text(c, f.Opening).TextColor(t.TextMuted)
		}
		if ui.Button(c, "設定期初餘額").FillWidth().Height(44).Disabled(sending).Clicked() {
			a.state.CloseAccountForms()
			a.state.OpenOpening(a.formAccount)
		}
		if f.IsCash && !f.Archived && ui.Button(c, "盤點現金").FillWidth().Height(44).Disabled(sending).Clicked() {
			a.state.CloseAccountForms()
			a.state.OpenCashCount(a.formAccount)
		}
	}
	saveText := "新增"
	if f.Editing() {
		saveText = "儲存"
	}
	formActions(c.Key("actions"), f.Change, online, saveText, f.Name != "", a.saveAccount)
	if f.Editing() {
		archive := ui.Button(c, archiveText(f.Archived, "這個帳戶")).FillWidth().Height(44).Disabled(!online || sending)
		if !f.Archived {
			archive.TextColor(t.Danger)
		}
		if archive.Clicked() {
			a.archiveAccount(!f.Archived)
		}
		why := "封存後記帳頁不能再選這個帳戶，舊交易照常顯示"
		if f.Archived {
			why = "取消封存後，記帳頁又可以選這個帳戶"
		}
		ui.Text(c, why).FontSize(13).TextColor(t.TextMuted)
	}
}

func archiveText(archived bool, what string) string {
	if archived {
		return "取消封存"
	}
	return "封存" + what
}

func nameField(c *ui.Context, name *string) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(t.Space(1)).Children(func() {
		caption := label(c, "名稱")
		ui.TextInput(c, name).LabelledBy(caption).FillWidth().Height(44).ReturnKey(ui.ReturnDone)
	})
}

func formActions(c *ui.Context, change screen.FormChange, online bool, saveText string, canSave bool, save func()) {
	formChange(c, change, online)
	sending := change.State == screen.ChangeSending
	if ui.PrimaryButton(c, saveText).FillWidth().Height(44).Disabled(!online || sending || !canSave).Clicked() {
		save()
	}
}

func (a *app) openingForm(c *ui.Context, f *screen.OpeningForm) {
	t := c.Theme()
	online := a.state.CanChangeAccounts()
	sending := f.Change.State == screen.ChangeSending
	ui.Row(c).FillWidth().Gap(t.Space(2)).Children(func() {
		if f.Foreign() {
			amountBox(c.Key("orig"), "期初", f.Orig, !f.CostActive, true, func() { f.CostActive = false })
			amountBox(c.Key("cost"), "台幣成本", f.Amount, f.CostActive, true, func() { f.CostActive = true })
		} else {
			amountBox(c.Key("amount"), "期初餘額", f.Amount, false, true, func() {})
		}
	})
	problems(c, f.Amount.Problem(), f.Orig.Problem())
	help := "開帳日當天的起始餘額。負數用 0 − 金額 = 輸入"
	if f.Foreign() {
		help = "開帳日當天帳戶裡的外幣，和換到它們花的台幣"
	}
	ui.Text(c, help).FontSize(13).TextColor(t.TextMuted)
	dateField(c.Key("date"), "開帳日", &f.Date)
	formChange(c, f.Change, online)
	box := f.Amount
	if f.Foreign() && !f.CostActive {
		box = f.Orig
	}
	calculator(c.Key("keypad"), box, f.Press, online && !sending, a.saveOpening)
}

func problems(c *ui.Context, lines ...string) {
	t := c.Theme()
	for _, line := range lines {
		if line != "" {
			ui.Text(c, line).FontSize(13).TextColor(t.Danger)
		}
	}
}

func formChange(c *ui.Context, change screen.FormChange, online bool) {
	t := c.Theme()
	switch {
	case change.State == screen.ChangeFailed:
		ui.Text(c, "沒有存成："+change.Error).TextColor(t.Danger)
	case change.State == screen.ChangeSending:
		ui.Row(c).Gap(t.Space(2)).AlignItems(ui.Center).Children(func() {
			ui.Spinner(c).Label("送出中")
			ui.Text(c, "送出中").TextColor(t.TextMuted)
		})
	case !online:
		ui.Text(c, "離線中：修改需要連線").FontSize(13).TextColor(t.TextMuted)
	}
}

func dateField(c *ui.Context, name string, date *string) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
		caption := ui.Text(c, name).TextColor(t.TextMuted)
		ui.Spacer(c)
		if d, err := time.Parse(time.DateOnly, *date); err == nil && ui.DateInput(c, &d).LabelledBy(caption).Height(44).Changed() {
			*date = d.Format(time.DateOnly)
		}
	})
}

func (a *app) cashCountForm(c *ui.Context, f *screen.CashCountForm) {
	t := c.Theme()
	online := a.state.CanChangeAccounts()
	sending := f.Change.State == screen.ChangeSending
	ui.Row(c).FillWidth().Children(func() { amountBox(c.Key("actual"), "實際金額", f.Actual, false, true, func() {}) })
	problems(c, f.Actual.Problem(), f.TrialError())
	dateField(c.Key("date"), "盤點日", &f.Date)
	ui.Column(c).FillWidth().Gap(t.Space(1)).Children(func() {
		line := func(name, value string) {
			ui.Row(c.Key(name)).FillWidth().Children(func() {
				ui.Text(c, name).TextColor(t.TextMuted)
				ui.Spacer(c)
				ui.Text(c, value).SingleLine()
			})
		}
		line("帳上餘額", f.BookBalance())
		line("差額", f.Difference())
		if f.Currency != rules.HomeCurrency {
			line("差額的台幣", f.HomeDifference())
		}
	})
	formChange(c, f.Change, online)
	calculator(c.Key("keypad"), f.Actual, f.Press, online && !sending, a.saveCashCount)
	if f.Editing() && ui.Button(c, "刪除這次盤點").FillWidth().Height(44).TextColor(t.Danger).Disabled(!online || sending).Clicked() {
		a.askingCountDelete = true
	}
}

func (a *app) countDeleteDialog(c *ui.Context) {
	t := c.Theme()
	if !a.askingCountDelete {
		return
	}
	ui.Modal(c, &a.askingCountDelete, func() {
		ui.Text(c, "刪除這次盤點？").FontSize(17).Bold()
		ui.Text(c, "刪除後，盤點的差額不再記入帳上。").TextColor(t.TextMuted)
		ui.Row(c).FillWidth().Gap(t.Space(2)).Justify(ui.End).Children(func() {
			if ui.Button(c, "不刪除").Height(44).AutoFocus().Clicked() {
				a.askingCountDelete = false
			}
			if ui.Button(c, "刪除").Height(44).TextColor(t.Danger).Clicked() {
				a.askingCountDelete = false
				a.deleteCashCount()
			}
		})
	})
}
