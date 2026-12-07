package main

import (
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) accountsView() {
	t := ui.Current().Theme()
	ui.Watch(a.rev.Get, func(_, _ int) {
		if a.state.Accounts.NeedsRead() {
			a.readAccounts()
			a.bump()
		}
	})
	ui.Column().Key("accounts").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(t.Space(3), t.Space(4))).Children(func() {
			ui.Text("帳戶").Style(s.FontSize(28), s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Show(func() bool {
				a.rev.Get()
				return a.state.Accounts.Loading
			}, func() {
				ui.Spinner().Label("讀取中")
			}, func() {
				iconButton("重新讀取", refreshIcon).Key("refresh").OnClick(func() {
					a.rereadAccounts()
				})
			})
			iconButton("新增付款帳戶", addIcon).Key("add").Disabled(func() bool {
				a.rev.Get()
				return !a.state.CanChangeAccounts()
			}).OnClick(func() {
				a.openAccountForm("")
			})
		})
		ui.Dynamic(func() {
			a.rev.Get()
			p := a.state.Accounts
			readError(p.Error, p.Loaded)
			offlineNote(a.state.CanChangeAccounts(), "離線中：修改帳戶需要連線")
			if p.Content.QueuedNote != "" {
				ui.Text(p.Content.QueuedNote).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Padding(0, t.Space(4), t.Space(2)))
			}
		})
		ui.ScrollView().Key("list").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Dynamic(func() {
				a.rev.Get()
				p := a.state.Accounts
				a.accountRows("active", p.Content.Active)
				if len(p.Content.Archived) > 0 {
					ui.Text("已封存").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Padding(t.Space(4), t.Space(4), t.Space(1)))
					a.accountRows("archived", p.Content.Archived)
				}
			})
		})
	})
}

func offlineNote(online bool, text string) {
	if !online {
		t := ui.Current().Theme()
		ui.Text(text).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Padding(0, t.Space(4), t.Space(2)))
	}
}

func (a *app) accountRows(group string, rows []screen.AccountRow) {
	t := ui.Current().Theme()
	for _, r := range rows {
		ui.Row().Key(group+"-"+r.ID).Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(t.Space(3), t.Space(4)), s.Gap(t.Space(3))).
			Role(ui.RoleButton).Label(r.Name).Focusable().OnClick(func() { a.openAccountForm(r.ID) }).Children(func() {
			ui.Icon(categoryIcon(r.Icon)).Style(s.FontSize(24), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(t.Space(0.5))).Children(func() {
				ui.Text(r.Name).Style(s.FontSize(17))
				if detail := r.Opening + r.FxCost; detail != "" {
					ui.Text(detail).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				}
			})
			ui.Column().Style(s.Align(s.End), s.Gap(t.Space(0.5)), s.NoShrink(true)).Children(func() {
				ui.Text(r.Balance).Style(s.FontSize(17), s.SingleLine(true))
				if r.Orig != "" {
					ui.Text(r.Orig).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				}
			})
			ui.Icon(nextIcon).Style(s.FontSize(17), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		})
		ui.Divider().Key("div-" + group + "-" + r.ID)
	}
}

func (a *app) openAccountForm(id string) {
	a.state.CloseAccountForms()
	a.formAccount = id
	a.state.OpenAccountForm(id)
	a.bump()
}

func (a *app) accountSheetKey() string {
	a.rev.Get()
	switch {
	case a.state.CashCount != nil:
		return "cash-count"
	case a.state.OpeningForm != nil:
		return "opening"
	case a.state.AccountForm != nil:
		if a.state.AccountForm.Editing() {
			return "account:" + a.formAccount
		}
		return "account:new"
	}
	return ""
}

func (a *app) accountSheets() {
	ui.Watch(a.rev.Get, func(_, _ int) {
		if trial, ok := a.state.CashCountWanted(); ok {
			a.tryCashCount(trial)
		}
	})
	ui.DynamicOn(a.accountSheetKey, func(key string) {
		switch {
		case key == "cash-count":
			closeCount := func() {
				if !a.askingCountDelete.Peek() {
					a.state.CloseAccountForms()
					a.bump()
				}
			}
			bottomSheet("現金盤點", closeCount, func() { a.cashCountForm() })
			a.countDeleteDialog()
		case key == "opening":
			bottomSheet("期初餘額", func() {
				a.state.CloseAccountForms()
				a.bump()
			}, func() { a.openingForm() })
		case key != "":
			title := "新增付款帳戶"
			if a.state.AccountForm != nil && a.state.AccountForm.Editing() {
				title = "帳戶設定"
			}
			bottomSheet(title, func() {
				a.state.CloseAccountForms()
				a.bump()
			}, func() { a.accountForm() })
		}
	})
}

func (a *app) accountForm() {
	f := a.state.AccountForm
	if f == nil {
		return
	}
	nameField(&f.Name, a.rev, a.bump)
	ui.Dynamic(func() {
		a.rev.Get()
		f := a.state.AccountForm
		if f == nil {
			return
		}
		online := a.state.CanChangeAccounts()
		sending := f.Change.State == screen.ChangeSending
		if !f.Editing() {
			kinds := []screen.Choice{{ID: "bank", Name: "銀行帳戶"}, {ID: "cash", Name: "現金"}}
			chips("種類", kinds, func(id string) bool { return (id == "cash") == f.IsCash }, func(id string) {
				f.ChooseCash(id == "cash")
				a.bump()
			}, nil)
			ui.Text(rules.MethodRule(f.IsCash)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			var currencies []screen.Choice
			for _, code := range f.Currencies() {
				currencies = append(currencies, screen.Choice{ID: code, Name: code})
			}
			chips("幣別", currencies, func(id string) bool { return id == f.Currency }, func(id string) {
				f.ChooseCurrency(id)
				a.bump()
			}, nil)
			ui.Text("幣別建立後不能修改").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		} else {
			ui.Text("幣別 " + f.Currency).Style(s.TextColor(s.Palette.TextMuted))
			if f.Opening != "" {
				ui.Text(f.Opening).Style(s.TextColor(s.Palette.TextMuted))
			}
			ui.Button("設定期初餘額").Style(s.Width(s.Fill), s.Height(44)).Disabled(sending || f.Opening == screen.Unknown).OnClick(func() {
				a.state.CloseAccountForms()
				a.state.OpenOpening(a.formAccount)
				a.bump()
			})
			if f.IsCash && !f.Archived {
				ui.Button("盤點現金").Style(s.Width(s.Fill), s.Height(44)).Disabled(sending).OnClick(func() {
					a.state.CloseAccountForms()
					a.state.OpenCashCount(a.formAccount)
					a.bump()
				})
			}
		}
		formActions(f.Change, online, saveText(f.Editing()), f.Name != "", a.saveAccount)
		if f.Editing() {
			archiveButton(f.Archived, "這個帳戶", online && !sending, a.archiveAccount)
			why := "封存後記帳頁不能再選這個帳戶，舊交易照常顯示"
			if f.Archived {
				why = "取消封存後，記帳頁又可以選這個帳戶"
			}
			ui.Text(why).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		}
	})
}

func archiveText(archived bool, what string) string {
	if archived {
		return "取消封存"
	}
	return "封存" + what
}

func nameField(name *string, rev *ui.Signal[int], onChange func()) {
	t := ui.Current().Theme()
	sig := ui.NewSignal(*name)
	ui.Watch(rev.Get, func(_, _ int) {
		if sig.Peek() != *name {
			sig.Set(*name)
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(1))).Children(func() {
		caption := label("名稱")
		ui.TextInput(sig).ReturnKey(ui.ReturnDone).OnChange(func() {
			*name = sig.Peek()
			onChange()
		}).LabelledBy(caption).Style(s.Width(s.Fill), s.Height(44))
	})
}

func formActions(change screen.FormChange, online bool, saveText string, canSave bool, save func()) {
	formChange(change, online)
	sending := change.State == screen.ChangeSending
	ui.PrimaryButton(saveText).Style(s.Width(s.Fill), s.Height(44)).Disabled(!online || sending || !canSave).OnClick(save)
}

func (a *app) openingForm() {
	t := ui.Current().Theme()
	ui.Dynamic(func() {
		a.rev.Get()
		f := a.state.OpeningForm
		if f == nil {
			return
		}
		online := a.state.CanChangeAccounts()
		sending := f.Change.State == screen.ChangeSending
		ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(2))).Children(func() {
			if f.Foreign() {
				staticAmountBox("期初", f.Orig, !f.CostActive, true, func() {
					f.CostActive = false
					a.bump()
				})
				staticAmountBox("台幣成本", f.Amount, f.CostActive, true, func() {
					f.CostActive = true
					a.bump()
				})
			} else {
				staticAmountBox("期初餘額", f.Amount, false, true, func() {})
			}
		})
		problems(f.Amount.Problem(), f.Orig.Problem())
		help := "開帳日當天的起始餘額。負數用 0 − 金額 = 輸入"
		if f.Foreign() {
			help = "開帳日當天帳戶裡的外幣，和換到它們花的台幣"
		}
		ui.Text(help).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		dateField("開帳日", &f.Date, a.bump)
		formChange(f.Change, online)
		box := f.Amount
		if f.Foreign() && !f.CostActive {
			box = f.Orig
		}
		calculator(box, func(k screen.CalcKey) {
			f.Press(k)
			a.bump()
		}, online && !sending, a.saveOpening)
	})
}

func problems(lines ...string) {
	for _, line := range lines {
		if line != "" {
			ui.Text(line).Style(s.FontSize(13), s.TextColor(s.Palette.Danger))
		}
	}
}

func formChange(change screen.FormChange, online bool) {
	t := ui.Current().Theme()
	switch {
	case change.State == screen.ChangeFailed:
		ui.Text("沒有存成：" + change.Error).Style(s.TextColor(s.Palette.Danger))
	case change.State == screen.ChangeSending:
		ui.Row().Style(s.Gap(t.Space(2)), s.Align(s.Center)).Children(func() {
			ui.Spinner().Label("送出中")
			ui.Text("送出中").Style(s.TextColor(s.Palette.TextMuted))
		})
	case !online:
		ui.Text("離線中：修改需要連線").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	}
}

func dateField(name string, date *string, onChange func()) {
	t := ui.Current().Theme()
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
		caption := ui.Text(name).Style(s.TextColor(s.Palette.TextMuted))
		ui.Spacer()
		if d, err := time.Parse(time.DateOnly, *date); err == nil {
			sig := ui.NewSignal(d)
			ui.DateInput(sig).LabelledBy(caption).Style(s.Height(44)).OnChange(func() {
				*date = sig.Peek().Format(time.DateOnly)
				onChange()
			})
		}
	})
}

func (a *app) cashCountForm() {
	t := ui.Current().Theme()
	ui.Dynamic(func() {
		a.rev.Get()
		f := a.state.CashCount
		if f == nil {
			return
		}
		online := a.state.CanChangeAccounts()
		sending := f.Change.State == screen.ChangeSending
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			staticAmountBox("實際金額", f.Actual, false, true, func() {})
		})
		problems(f.Actual.Problem(), f.TrialError())
		dateField("盤點日", &f.Date, a.bump)
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(1))).Children(func() {
			line := func(name, value string) {
				ui.Row().Key(name).Style(s.Width(s.Fill)).Children(func() {
					ui.Text(name).Style(s.TextColor(s.Palette.TextMuted))
					ui.Spacer()
					ui.Text(value).Style(s.SingleLine(true))
				})
			}
			line("帳上餘額", f.BookBalance())
			line("差額", f.Difference())
			if f.Currency != rules.HomeCurrency {
				line("差額的台幣", f.HomeDifference())
			}
		})
		formChange(f.Change, online)
		calculator(f.Actual, func(k screen.CalcKey) {
			f.Press(k)
			a.bump()
		}, online && !sending, a.saveCashCount)
		if f.Editing() {
			ui.Button("刪除這次盤點").Style(s.Width(s.Fill), s.Height(44), s.TextColor(s.Palette.Danger)).Disabled(!online || sending).OnClick(func() {
				a.askingCountDelete.Set(true)
			})
		}
	})
}

func (a *app) countDeleteDialog() {
	t := ui.Current().Theme()
	ui.Dialog(a.askingCountDelete, func(_ ui.Element) {
		ui.Text("刪除這次盤點？").Style(s.FontSize(17), s.FontWeight(s.Bold))
		ui.Text("刪除後，盤點的差額不再記入帳上。").Style(s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(2)), s.Justify(s.End)).Children(func() {
			ui.Button("不刪除").Style(s.Height(44)).AutoFocus().OnClick(func() {
				a.askingCountDelete.Set(false)
			})
			ui.Button("刪除").Style(s.Height(44), s.TextColor(s.Palette.Danger)).OnClick(func() {
				a.askingCountDelete.Set(false)
				a.deleteCashCount()
			})
		})
	})
}
