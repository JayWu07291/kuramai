package main

import (
	"strings"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) accountsView() {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Key("accounts").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(t.Space(3), t.Space(4))).Children(func() {
			ui.Text("帳戶").Style(s.FontSize(28), s.FontWeight(s.Bold))
			ui.Spacer()
			iconButton("重新讀取", refreshIcon).Key("refresh").OnClick(func() {
				a.reread()
			})
			iconButton("新增付款帳戶", addIcon).Key("add").Disabled(func() bool {
				a.rev.Get()
				return !a.state.CanChangeAccounts()
			}).OnClick(func() {
				a.openAccountForm("")
			})
		})
		ui.ScrollView().Scrollbars(false).Key("list").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Dynamic(func() {
				a.rev.Get()
				p := a.state.Accounts
				a.accountRows("active", p.Active)
				if len(p.Archived) > 0 {
					ui.Text("已封存").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Padding(t.Space(4), t.Space(4), t.Space(1)))
					a.accountRows("archived", p.Archived)
				}
			})
			floatClearanceSpace()
		})
	})
}

func (a *app) accountRows(group string, rows []screen.AccountRow) {
	t := ui.Current().Theme()
	for _, r := range rows {
		ui.Row().Key(group+"-"+r.ID).Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(t.Space(3), t.Space(4)), s.Gap(t.Space(3))).
			Role(ui.RoleButton).Label(r.Name).Focusable().OnClick(func() { a.openAccountForm(r.ID) }).Children(func() {
			ui.Icon(categoryIcon(r.Icon)).Style(s.FontSize(24), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(t.Space(0.5))).Children(func() {
				ui.Text(r.Name).Style(s.FontSize(17))
				if r.Opening != "" {
					ui.Text(r.Opening).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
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
			a.bottomSheet("現金盤點", closeCount, func() { a.cashCountForm() })
			a.countDeleteDialog()
		case key == "opening":
			a.bottomSheet("期初餘額", func() {
				a.state.CloseAccountForms()
				a.bump()
			}, func() { a.openingForm() })
		case key != "":
			title := "新增付款帳戶"
			if a.state.AccountForm != nil && a.state.AccountForm.Editing() {
				title = "帳戶設定"
			}
			a.bottomSheet(title, func() {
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
	a.nameField(&f.Name)
	ui.Dynamic(func() {
		a.rev.Get()
		f := a.state.AccountForm
		if f == nil {
			return
		}
		online := a.state.CanChangeAccounts()
		sending := f.Change.State == screen.ChangeSending
		if !f.Editing() {
			var kinds []screen.Choice
			for _, k := range f.Kinds() {
				kinds = append(kinds, screen.Choice{ID: string(k), Name: k.Label()})
			}
			a.chips("種類", kinds, func(id string) bool { return id == string(f.Kind) }, func(id string) {
				f.ChooseKind(rules.AccountKind(id))
				a.bump()
			}, nil)
			ui.Text(rules.MethodRule(f.Kind)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			var currencies []screen.Choice
			for _, code := range f.Currencies() {
				currencies = append(currencies, screen.Choice{ID: code, Name: code})
			}
			a.chips("幣別", currencies, func(id string) bool { return id == f.Currency }, func(id string) {
				f.ChooseCurrency(id)
				a.bump()
			}, nil)
			ui.Text("幣別建立後不能修改").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		} else {
			ui.Text("幣別 " + f.Currency).Style(s.TextColor(s.Palette.TextMuted))
			if f.Opening != "" {
				ui.Text(f.Opening).Style(s.TextColor(s.Palette.TextMuted))
			}
			a.wideButton("設定期初餘額", false, sending, func() {
				a.state.CloseAccountForms()
				a.state.OpenOpening(a.formAccount)
				a.bump()
			})
			if f.Kind != rules.AccountInvestment && !f.Archived {
				a.wideButton("盤點", false, sending, func() {
					a.state.CloseAccountForms()
					a.state.OpenCashCount(a.formAccount)
					a.bump()
				})
			}
		}
		a.formActions(f.Change, online, saveText(f.Editing()), f.Name != "", a.saveAccount)
		if f.Editing() {
			a.wideButton(archiveText(f.Archived, "這個帳戶"), !f.Archived, !online || sending, func() { a.archiveAccount(!f.Archived) })
			why := "封存後記帳頁不能再選這個帳戶，舊交易照常顯示"
			if f.Archived {
				why = "取消封存後，記帳頁又可以選這個帳戶"
			}
			ui.Text(why).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		}
	})
}

func (a *app) wideButton(label string, danger, off bool, act func()) {
	ui.Row().Style(s.Width(s.Fill)).Children(func() {
		a.pillOf(label, pillPanel, danger, func() bool { return off }, act)
	})
}

func archiveText(archived bool, what string) string {
	if archived {
		return "取消封存"
	}
	return "封存" + what
}

func (a *app) nameField(name *string) {
	sig := ui.NewSignal(*name)
	ui.Watch(a.rev.Get, func(_, _ int) {
		if sig.Peek() != *name {
			sig.Set(*name)
		}
	})
	ui.Watch(sig.Get, func(text, _ string) {
		if *name != text {
			*name = text
			a.bump()
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		label("名稱")
		a.field(sig, fieldSpec{label: "名稱", placeholder: "名稱", panel: true}).ReturnKey(ui.ReturnDone)
	})
}

func (a *app) formActions(change screen.FormChange, online bool, saveText string, canSave bool, save func()) {
	formChange(change, online)
	sending := change.State == screen.ChangeSending
	ui.Row().Style(s.Width(s.Fill)).Children(func() {
		a.pillOf(saveText, pillPrimary, false, func() bool { return !online || sending || !canSave }, save)
	})
}

func (a *app) openingForm() {
	ui.Dynamic(func() {
		a.rev.Get()
		t := ui.Current().Theme()
		f := a.state.OpeningForm
		if f == nil {
			return
		}
		online := a.state.CanChangeAccounts()
		sending := f.Change.State == screen.ChangeSending
		ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(2))).Children(func() {
			a.amountBox(amountBox{key: "opening", label: "期初餘額", box: f.Amount, sub: "期初餘額 " + f.Amount.Currency})
		})
		problems(f.Amount.Problem())
		help := "開帳日當天的起始餘額。負數用 0 − 金額 = 輸入"
		if f.Foreign() {
			help = "開帳日當天帳戶裡的外幣"
		}
		ui.Text(help).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		a.dateField("開帳日", &f.Date, a.bump)
		formChange(f.Change, online)
		a.calculator(f.Amount, func(k screen.CalcKey) {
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
	switch change.State {
	case screen.ChangeFailed:
		ui.Text("沒有存成：" + change.Error).Style(s.TextColor(s.Palette.Danger))
	case screen.ChangeSending:
		ui.Row().Style(s.Gap(t.Space(2)), s.Align(s.Center)).Children(func() {
			ui.Spinner().Label("送出中")
			ui.Text("送出中").Style(s.TextColor(s.Palette.TextMuted))
		})
	}
}

func (a *app) dateField(name string, date *string, onChange func()) {
	open := ui.NewSignal(false)
	month := ui.NewSignal(monthOfDate(*date))
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(name).Style(s.Grow(1), s.TextColor(s.Palette.TextMuted))
		a.roundedBox(ui.Row().Key("date-"+name).Style(s.Height(tapTarget), s.Padding(0, 16), s.Align(s.Center), s.Gap(8)), raised, nil, capsule).
			Role(ui.RoleButton).Label(name + " " + *date).Focusable().OnClick(func() {
			month.Set(monthOfDate(*date))
			open.Set(true)
		}).Children(func() {
			ui.Icon(calendarIcon).Style(s.FontSize(20), s.TextColor(s.Palette.TextMuted))
			ui.Text(strings.ReplaceAll(*date, "-", "/")).Style(s.FontSize(17))
		})
	})
	ui.Dialog(open, func(panel ui.Element) {
		a.dialogPanel(panel, datePickerWidth)
		a.monthPanel(month, func() string { return *date }, func(d string) {
			*date = d
			open.Set(false)
			onChange()
		})
	})
}

func monthOfDate(date string) string {
	if len(date) < 7 {
		return date
	}
	return date[:7]
}

func (a *app) cashCountForm() {
	ui.Dynamic(func() {
		a.rev.Get()
		t := ui.Current().Theme()
		f := a.state.CashCount
		if f == nil {
			return
		}
		online := a.state.CanChangeAccounts()
		sending := f.Change.State == screen.ChangeSending
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			a.amountBox(amountBox{key: "actual", label: "實際金額", box: f.Actual, sub: "實際金額 " + f.Actual.Currency})
		})
		problems(f.Actual.Problem(), f.TrialError())
		a.dateField("盤點日", &f.Date, a.bump)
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
		a.calculator(f.Actual, func(k screen.CalcKey) {
			f.Press(k)
			a.bump()
		}, online && !sending, a.saveCashCount)
		if f.Editing() {
			a.wideButton("刪除這次盤點", true, !online || sending, func() {
				a.askingCountDelete.Set(true)
			})
		}
	})
}

func (a *app) countDeleteDialog() {
	a.confirmDialog(a.askingCountDelete, "刪除這次盤點？", "刪除後，盤點的差額不再記入帳上。", "不刪除", "刪除", func() {
		a.askingCountDelete.Set(false)
	}, func() {
		a.askingCountDelete.Set(false)
		a.platform.Haptic(HapticWarning)
		a.deleteCashCount()
	})
}
