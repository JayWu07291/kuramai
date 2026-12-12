package main

import (
	"fmt"
	"strings"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const accountRowTall = 56

func (a *app) accountsView() {
	ui.Column().Key("accounts").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		topBar("帳戶", nil, func() {
			ui.Show(func() bool {
				a.rev.Get()
				p := a.state.Accounts
				return p.Ready && p.Error == ""
			}, func() {
				a.bareIcon("新增付款帳戶", addIcon, 24, nil, func() { a.openAccountForm("") })
			})
		})
		scroll := ui.NewScrollState()
		shrinkOnScroll(scroll.Y, a.capsuleMini)
		ui.ScrollView().Scrollbars(false).Key("list").TrackScroll(scroll).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Dynamic(func() {
				a.rev.Get()
				p := a.state.Accounts
				ui.Column().Key("groups").Style(s.Width(s.Fill), s.Gap(24), s.Padding(4, pageX, 0)).Children(func() {
					if p.Error != "" {
						a.emptyState(emptyPage, warningIcon, "讀不到帳戶", p.Error, &emptyAction{label: "重試", icon: refreshIcon, secondary: true, busy: a.retrying.Get, do: a.retry})
						return
					}
					if !p.Ready {
						a.accountsSkeleton()
						return
					}
					if p.Ready && len(p.Groups) == 0 {
						a.emptyState(emptyPage, walletIcon, "還沒有付款帳戶", "新增現金或銀行帳戶後，就能記第 1 筆。",
							&emptyAction{label: "新增付款帳戶", do: func() { a.openAccountForm("") }})
					}
					for _, g := range p.Groups {
						a.accountGroup(g.Label, g.Rows)
					}
					if n := len(p.Archived); n > 0 {
						a.card("archived-row", func() {
							a.accountRowView(screen.AccountRow{ID: "archived", Name: "已封存", Amount: fmt.Sprint(n)}, archiveIcon, false, true, func(ui.Rect) {
								a.archivedOpen.Set(true)
							})
						})
					}
				})
			})
			floatClearanceSpace()
		})
	})
}

func (a *app) accountsSkeleton() {
	groups := []struct {
		label float32
		rows  []float32
	}{{72, []float32{56, 104, 48}}, {40, []float32{88}}, {56, []float32{64, 56}}}
	ui.Column().Key("skeleton").Style(s.Width(s.Fill), s.Gap(24), ui.LiveOpacity(loadingPulse())).Role(ui.RoleProgress).Label("載入中").Children(func() {
		for g, group := range groups {
			ui.Column().Key(fmt.Sprint("skeleton-group-", g)).Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				a.bone("label", group.label, 12, capsule, surface)
				a.card(fmt.Sprint("skeleton-card-", g), func() {
					for i, w := range group.rows {
						ui.Row().Key(fmt.Sprint("bone-row-", i)).Style(s.Width(s.Fill), s.Height(singleRow), s.Padding(0, 16), s.Align(s.Center), s.Gap(12)).Children(func() {
							a.bone("icon", 24, 24, 8, raised)
							a.bone("name", w, 14, capsule, raised)
							ui.Row().Style(s.Grow(1))
							a.bone("amount", 64, 14, capsule, raised)
						})
					}
				})
			})
		}
	})
}

func (a *app) accountGroup(label string, rows []screen.AccountRow) {
	ui.Column().Key("group-"+label).Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		if label != "" {
			sectionTitle(label).Style(s.FontWeight(s.Semibold))
		}
		a.card("card-"+label, func() {
			for i, r := range rows {
				a.accountRowView(r, accountIcon(r.Kind), i < len(rows)-1, false, func(from ui.Rect) { a.openAccount(r.ID, from) })
			}
		})
	})
}

func (a *app) accountRowView(r screen.AccountRow, icon *ui.SVG, line, muted bool, open func(from ui.Rect)) {
	h := float32(singleRow)
	if r.Note != "" || r.Sub != "" {
		h = accountRowTall
	}
	leaving := func() bool { return r.ID != "" && a.leavingAccount.Get() == r.ID }
	ui.Column().Key("leave-"+r.ID).Style(s.Width(s.Fill), s.Overflow(s.Clip), s.NoShrink(true),
		s.Height(func() s.Length {
			if leaving() {
				return s.Px(0)
			}
			return s.Px(h)
		}),
		ui.Animate(&ui.Transition{Animation: motion("row-collapse").animation(), Height: true})).Children(func() {
		a.accountRowBody(r, icon, h, line, muted, leaving, open)
	})
}

func (a *app) accountRowBody(r screen.AccountRow, icon *ui.SVG, h float32, line, muted bool, leaving func() bool, open func(from ui.Rect)) {
	var label strings.Builder
	label.WriteString(r.Name)
	for _, part := range []string{r.Amount, r.Sub} {
		if part != "" {
			label.WriteString("，")
			label.WriteString(part)
		}
	}
	row := ui.Row().Key("account-" + r.ID)
	row.Style(s.Width(s.Fill), s.Height(h), s.NoShrink(true), s.Padding(0, 12, 0, 16), s.Align(s.Center), s.Gap(12), s.Position(s.Relative),
		s.Opacity(func() float32 {
			if leaving() {
				return 0
			}
			return 1
		}),
		ui.Animate(&ui.Transition{Animation: motion("row-fade-out").animation(), Opacity: true}),
		s.Pressed(s.Opacity(0.6))).Role(ui.RoleButton).Label(label.String()).Focusable().OnClick(func() { open(row.Bounds()) }).Children(func() {
		ui.Icon(icon).Style(s.FontSize(24), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		fly := func(part string) []s.Attr {
			if r.ID != a.flyAccount || a.state.AccountPageID() == r.ID {
				return nil
			}
			return []s.Attr{flyFrom("account", r.ID, part, "page-into-row")}
		}
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			ui.Text(r.Name).Style(append([]s.Attr{s.FontSize(17), s.FontWeight(s.Medium), s.SingleLine(true)}, fly("name")...)...)
			if r.Note != "" {
				ui.Text(r.Note).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			}
		})
		ui.Column().Style(s.Align(s.End), s.NoShrink(true)).Children(func() {
			amount := append([]s.Attr{s.FontSize(17), s.SingleLine(true)}, fly("amount")...)
			if muted {
				amount = append(amount, s.TextColor(s.Palette.TextMuted))
			}
			ui.Text(r.Amount).Style(amount...)
			if r.Sub != "" {
				ui.Text(r.Sub).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			}
		})
		ui.Icon(nextIcon).Style(s.FontSize(18), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		if line {
			hairline(iconLine)
		}
	})
}

func (a *app) openAccount(id string, from ui.Rect) {
	a.accountFrom, a.flyAccount = from, id
	a.state.OpenAccount(id)
	a.reload()
	a.bump()
}

func (a *app) closeAccount() {
	a.state.CloseAccount()
	a.bump()
	ui.Current().After(motion("page-into-row").duration, func() {
		if a.state.AccountPageID() == "" {
			a.flyAccount = ""
			a.bump()
		}
	})
}

func (a *app) openAccountForm(id string) {
	a.state.CloseAccountForms()
	a.formAccount = id
	a.state.OpenAccountForm(id)
	a.acctPad.Set(false)
	a.bump()
}

func (a *app) closeAccountForm() {
	a.state.CloseAccountForms()
	a.settleOpen.Set(false)
	a.bump()
}

func (a *app) accountPages() {
	ui.Show(a.archivedOpen.Get, func() {
		a.pushPage("archived-page", "已封存", func() { a.archivedOpen.Set(false) }, nil, func() {
			ui.ScrollView().Scrollbars(false).Key("archived-list").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(4, pageX, 0)).Children(func() {
					ui.Dynamic(func() {
						a.rev.Get()
						a.accountGroup("", a.state.Accounts.Archived)
					})
				})
				floatClearanceSpace()
			})
		})
	})
	ui.DynamicOn(func() string {
		a.rev.Get()
		return a.state.AccountPageID()
	}, func(id string) {
		if id != "" {
			a.accountPage(id)
		}
	})
	ui.Show(func() bool {
		a.rev.Get()
		return a.state.AccountForm != nil
	}, func() {
		title := "新增付款帳戶"
		if f := a.state.AccountForm; f != nil && f.Editing() {
			title = "帳戶設定"
		}
		a.pushPage("account-form", title, a.closeAccountForm, nil, a.accountForm)
	})
	ui.Show(a.settleOpen.Get, func() {
		a.pushPage("settle-page", "交割帳戶", func() { a.settleOpen.Set(false) }, nil, a.settlementPicker)
	})
	a.archiveDialog()
	a.accountCurrencyDialog()
}

func (a *app) accountPage(id string) {
	page := func() *screen.AccountPage {
		a.rev.Get()
		return a.state.AccountPage
	}
	title := func() string {
		if p := page(); p != nil {
			return p.Name
		}
		return ""
	}
	var flyName, flyAmount []s.Attr
	if a.accountFrom.W > 0 {
		flyName, flyAmount = []s.Attr{flyFrom("account", id, "name", "row-into-page")}, []s.Attr{flyFrom("account", id, "amount", "row-into-page")}
	}
	scroll := ui.NewScrollState()
	compact := ui.NewSignal(false)
	shrinkOnScroll(scroll.Y, compact)
	a.pushPageFrom("account-page", title, flyName, a.accountFrom, a.closeAccount, func() {
		a.bareIcon("帳戶設定", slidersIcon, 24, nil, func() { a.openAccountForm(id) })
	}, func() {
		ui.Box().Key("account-body").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Position(s.Relative)).Children(func() {
			ui.ScrollView().Scrollbars(false).Key("account-scroll").TrackScroll(scroll).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Dynamic(func() {
					p := page()
					if p == nil {
						return
					}
					ui.Column().Key("balance").Style(s.Width(s.Fill), s.Padding(8, pageX, 24), s.Gap(4)).Children(func() {
						ui.Text(p.Label).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
						ui.Text(p.Big).Style(append([]s.Attr{s.FontSize(28), s.FontWeight(s.Bold), s.SingleLine(true)}, flyAmount...)...)
						if p.Small != "" {
							ui.Text(p.Small).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
						}
					})
					if p.Error != "" {
						a.emptyState(emptyPage, warningIcon, "讀不到這個帳戶的交易", p.Error, &emptyAction{label: "重試", icon: refreshIcon, secondary: true, busy: a.retrying.Get, do: a.retry})
					}
				})
				a.cardList("account-months", "account-"+id, func() []cardItem {
					p := page()
					if p == nil {
						return nil
					}
					return monthItems(p.Months)
				})
				floatClearanceSpace()
			})
			ui.Dynamic(func() {
				p := page()
				if p == nil || len(p.Actions) == 0 {
					return
				}
				var acts []floatingAction
				for _, x := range p.Actions {
					acts = append(acts, floatingAction{label: x.Label(), icon: actionIcon(x), do: func() { a.accountAct(x) }})
				}
				a.shrinkingActions(compact.Get, acts...)
			})
		})
	})
}

func monthItems(months []screen.AccountMonth) []cardItem {
	var out []cardItem
	for i, m := range months {
		out = append(out, cardItem{Key: "head-" + m.Month, Part: partHead, Head: m.Head, Total: m.Total, Gap: i > 0, Last: len(m.Rows) == 0})
		out = append(out, rowItems(m.Rows)...)
	}
	return out
}

func actionIcon(x screen.AccountAction) *ui.SVG {
	switch x {
	case screen.ActionCount:
		return countIcon
	case screen.ActionTransfer:
		return transferIcon
	case screen.ActionExchange:
		return exchangeIcon
	case screen.ActionTopUp:
		return addIcon
	case screen.ActionBuy:
		return buyIcon
	}
	return sellIcon
}

func (a *app) accountAct(x screen.AccountAction) {
	a.state.AccountAct(x)
	a.bump()
}

func (a *app) openOpening() {
	a.state.CloseAccountSheets()
	a.state.OpenOpening(a.state.AccountPageID())
	a.bump()
}

func (a *app) accountSheetKey() string {
	a.rev.Get()
	switch {
	case a.state.CashCount != nil:
		return "cash-count"
	case a.state.OpeningForm != nil:
		return "opening"
	case a.state.SellForm != nil:
		return "sell"
	}
	return ""
}

func (a *app) accountSheets() {
	ui.Watch(a.rev.Get, func(_, _ int) {
		if trial, ok := a.state.CashCountWanted(); ok {
			a.tryCashCount(trial)
		}
		if trial, ok := a.state.SellCostWanted(); ok {
			a.readSaleCost(trial)
		}
		for _, c := range a.state.TodayRatesWanted() {
			a.readTodayRate(c)
		}
	})
	closeSheet := func() {
		a.state.CloseAccountSheets()
		a.bump()
	}
	ui.DynamicOn(a.accountSheetKey, func(key string) {
		switch key {
		case "cash-count":
			closeCount := func() {
				if !a.askingCountDelete.Peek() {
					closeSheet()
				}
			}
			var trailing func()
			if f := a.state.CashCount; f != nil && f.Editing() {
				trailing = func() {
					a.bareIcon("刪除這次盤點", deleteIcon, 22, a.color(func(r roles) s.Color { return r.Danger }), func() { a.askingCountDelete.Set(true) })
				}
			}
			a.bottomSheetOf(sheetSpec{title: "盤點", close: closeCount, trailing: trailing, body: a.cashCountForm, footer: a.cashCountPad})
			a.countDeleteDialog()
		case "opening":
			title := "期初餘額"
			if p := a.state.AccountPage; p != nil {
				title = screen.OpeningLabel(p.Kind)
			}
			a.openingShake = ui.NewAnimated(0, ui.Animation{})
			a.bottomSheetOf(sheetSpec{title: title, close: closeSheet, body: a.openingForm, footer: a.openingPad})
		case "sell":
			proceeds, cost := ui.NewAnimated(0, ui.Animation{}), ui.NewAnimated(0, ui.Animation{})
			a.saleShakes = [2]*ui.Animated{proceeds, cost}
			a.bottomSheetOf(sheetSpec{title: "賣出", close: closeSheet, body: func() { a.sellForm(proceeds, cost) }, footer: a.sellPad})
		}
	})
}

func (a *app) accountForm() {
	ui.ScrollView().Scrollbars(false).Key("account-form-scroll").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(16), s.Padding(8, pageX, 24)).Children(func() {
			if f := a.state.AccountForm; f != nil {
				a.accountNameField(f)
			}
			ui.Dynamic(func() {
				a.rev.Get()
				f := a.state.AccountForm
				if f == nil {
					return
				}
				if f.Editing() {
					a.accountSettingsRows(f)
					return
				}
				a.newAccountFields(f)
			})
		})
	})
	ui.Dynamic(func() {
		a.rev.Get()
		f := a.state.AccountForm
		if f == nil {
			return
		}
		sending := f.Change.State == screen.ChangeSending
		if !f.Editing() && a.acctPad.Get() {
			panel := ui.Column().Key("opening-pad").Style(s.Width(s.Fill), s.Gap(8), s.Padding(bottomPad(0, 0)),
				ui.Animate(enterExit("slide-in", "pad-out", ui.Transition{Pose: true})), s.Enter(s.TranslatePercent(0, 100)), s.Exit(s.TranslatePercent(0, 100)))
			a.dragToDismiss(panel, func() { a.acctPad.Set(false) })
			a.rounded(panel, surface, sheetRadius, sheetRadius, 0, 0).Children(func() {
				ui.Row().Key("pad-grabber").Style(s.Width(s.Fill), s.Height(20), s.Justify(s.Center), s.Align(s.Center)).
					Role(ui.RoleButton).Label("收起計算機").Focusable().OnClick(func() { a.acctPad.Set(false) }).Children(func() {
					a.roundedBox(ui.Row().Style(s.Width(36), s.Height(5)), func(r roles) s.Color { return r.TextMuted }, nil, capsule)
				})
				a.calculator(f.Opening, func(k screen.CalcKey) {
					f.Press(k)
					a.bump()
				}, !sending, func() { a.acctPad.Set(false) })
			})
			return
		}
		ui.Column().Key("account-save").Style(s.Width(s.Fill), s.Gap(8), s.Padding(bottomPad(8, 0))).Children(func() {
			formChange(f.Change, true)
			ui.Row().Style(s.Width(s.Fill)).Children(func() {
				a.pillOf(saveText(f.Editing()), pillPrimary, false, func() bool { return sending || !f.CanSave() }, a.saveAccount)
			})
		})
	})
}

func (a *app) accountNameField(f *screen.AccountForm) {
	sig := ui.NewSignal(f.Name)
	ui.Watch(sig.Get, func(text, _ string) {
		if f := a.state.AccountForm; f != nil && f.Name != text {
			f.Name = text
			a.bump()
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		sectionTitle("名稱")
		a.field(sig, fieldSpec{label: "名稱", placeholder: "例如：玉山", bad: func() bool {
			a.rev.Get()
			f := a.state.AccountForm
			return f != nil && f.NameTaken()
		}}).ReturnKey(ui.ReturnDone).OnFocus(func(on bool) {
			if on {
				a.acctPad.Set(false)
			}
		})
		ui.Text(func() string {
			a.rev.Get()
			if f := a.state.AccountForm; f != nil && f.NameTaken() {
				return "已有這個名稱"
			}
			return ""
		}).Style(s.Height(18), s.FontSize(13), s.TextColor(s.Palette.Danger))
	})
}

func (a *app) newAccountFields(f *screen.AccountForm) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		sectionTitle("種類")
		var segs []segment
		for _, k := range f.Kinds() {
			segs = append(segs, segment{key: string(k), label: screen.KindName(k), on: func() bool {
				a.rev.Get()
				f := a.state.AccountForm
				return f != nil && f.Kind == k
			}, pick: func() {
				if f := a.state.AccountForm; f != nil {
					f.ChooseKind(k)
					a.bump()
				}
			}})
		}
		a.segmented("種類", func() float32 { return (ui.Current().Size().Get().Width - 2*pageX - 8) / 4 }, segs)
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		sectionTitle("幣別")
		locked := f.Kind == rules.AccountInvestment
		a.formButton("幣別 "+f.Currency+" "+screen.CurrencyName(f.Currency), f.Currency+"　"+screen.CurrencyName(f.Currency), nil, !locked, func() {
			if locked {
				return
			}
			a.acctPad.Set(false)
			idx := 0
			for i, c := range rules.Currencies {
				if c == f.Currency {
					idx = i
				}
			}
			a.acctWheel.Set(idx)
			a.acctCurrencyOpen.Set(true)
		})
		note := "建立後不能改"
		if locked {
			note = "投資帳戶只能用新台幣"
		}
		sectionTitle(note)
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		label := screen.OpeningLabel(f.Kind)
		if f.Kind != rules.AccountInvestment && f.Currency != rules.HomeCurrency {
			label += "（" + screen.CurrencyName(f.Currency) + "）"
		}
		sectionTitle(label)
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			a.amountBox(amountBox{key: "opening-amount", label: label, box: f.Opening, onPage: true, bad: f.Opening.Problem() != "", active: a.acctPad.Get(), choose: func() { a.acctPad.Set(true) }})
		})
		problems(f.Opening.Problem())
	})
	a.dateField("開帳日", &f.OpeningDate, true, a.bump)
	if f.Kind == rules.AccountInvestment {
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			sectionTitle("交割帳戶")
			name := f.SettlementName
			if name == "" {
				name = "沒有台幣銀行帳戶"
			}
			a.formButton("交割帳戶 "+name, name, bankIcon, true, func() {
				a.acctPad.Set(false)
				a.settleOpen.Set(true)
			})
		})
	}
}

func (a *app) formButton(label, text string, icon *ui.SVG, chevron bool, act func()) {
	a.rounded(ui.Row().Key("button-"+label).Style(s.Width(s.Fill), s.Height(48), s.Padding(0, 12), s.Gap(12), s.Align(s.Center), s.Pressed(s.Opacity(0.6))), surface, inputRadius).
		Role(ui.RoleButton).Label(label).Focusable().OnClick(act).Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.FontSize(24), s.TextColor(s.Palette.TextMuted))
		}
		ui.Text(text).Style(s.Grow(1), s.FontSize(17), s.SingleLine(true))
		if chevron {
			ui.Icon(nextIcon).Style(s.FontSize(18), s.TextColor(s.Palette.TextMuted))
		}
	})
}

func (a *app) accountSettingsRows(f *screen.AccountForm) {
	type row struct {
		label, value string
		open         func()
	}
	rows := []row{{"種類", f.KindName(), nil}, {"幣別", f.Currency + " " + screen.CurrencyName(f.Currency), nil}}
	rows = append(rows, row{screen.OpeningLabel(f.Kind), f.OpeningText, a.openOpening})
	if f.Kind == rules.AccountInvestment {
		rows = append(rows, row{"交割帳戶", f.SettlementName, nil})
	}
	a.card("settings-rows", func() {
		for i, r := range rows {
			el := ui.Row().Key("setting-"+r.label).Style(s.Width(s.Fill), s.Height(formRow), s.Padding(0, 12, 0, 16), s.Gap(12), s.Align(s.Center), s.Position(s.Relative)).
				Role(ui.RoleButton).Label(r.label + " " + r.value)
			if r.open != nil {
				el.Focusable().OnClick(r.open).Style(s.Pressed(s.Opacity(0.6)))
			}
			el.Children(func() {
				ui.Text(r.label).Style(s.Grow(1), s.FontSize(17))
				color := s.Palette.TextMuted
				if r.open != nil {
					color = s.Palette.Text
				}
				ui.Text(r.value).Style(s.FontSize(17), s.SingleLine(true), s.TextColor(color))
				if r.open != nil {
					ui.Icon(nextIcon).Style(s.FontSize(18), s.TextColor(s.Palette.TextMuted))
				}
				if i < len(rows)-1 {
					hairline(16)
				}
			})
		}
	})
	sending := f.Change.State == screen.ChangeSending
	label, icon := "封存這個帳戶", archiveIcon
	if f.Archived {
		label, icon = "取消封存", unarchiveIcon
	}
	a.rounded(ui.Row().Key("archive").Style(s.Width(s.Fill), s.Height(50), s.Justify(s.Center), s.Align(s.Center), s.Gap(8), s.Margin(8, 0, 0),
		s.Pressed(s.Opacity(0.8)), s.Disabled(s.Opacity(0.4))), surface, capsule).
		Role(ui.RoleButton).Label(label).Disabled(func() bool { return sending }).Focusable().OnClick(func() {
		if sending {
			return
		}
		if f.Archived {
			a.archiveAccount(false)
			return
		}
		a.askingArchive.Set(true)
	}).Children(func() {
		color := a.color(func(r roles) s.Color {
			if f.Archived {
				return r.Accent
			}
			return r.Danger
		})
		ui.Icon(icon).Style(s.FontSize(20), s.TextColor(color))
		ui.Text(label).Style(s.FontSize(17), s.FontWeight(s.Semibold), s.TextColor(color))
	})
}

func (a *app) archiveDialog() {
	ui.Dialog(a.askingArchive, func(panel ui.Element) {
		name := "這個帳戶"
		if f := a.state.AccountForm; f != nil {
			name = "「" + f.Name + "」"
		}
		a.dialogPanel(panel, dialogWidth)
		dialogTitle("封存" + name + "？")
		ui.Text("封存後記帳頁不能再選這個帳戶，舊交易照常顯示。").Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Margin(4, 0, 0)).Children(func() {
			a.pill("取消", false, false, nil, func() { a.askingArchive.Set(false) })
			a.pill("封存", false, true, nil, func() {
				a.askingArchive.Set(false)
				a.platform.Haptic(HapticWarning)
				a.archiveAccount(true)
			})
		})
	})
}

func (a *app) accountCurrencyDialog() {
	var choices []screen.Choice
	for _, c := range rules.Currencies {
		choices = append(choices, screen.Choice{ID: c, Name: c + " " + screen.CurrencyName(c)})
	}
	a.currencyWheel(a.acctCurrencyOpen, a.acctWheel, func() []screen.Choice { return choices }, func(id string) {
		if f := a.state.AccountForm; f != nil {
			f.ChooseCurrency(id)
		}
	})
}

func (a *app) settlementPicker() {
	ui.ScrollView().Scrollbars(false).Key("settle-list").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(8, pageX, 24)).Children(func() {
			ui.Dynamic(func() {
				a.rev.Get()
				f := a.state.AccountForm
				if f == nil {
					return
				}
				choices := f.SettlementChoices()
				if len(choices) == 0 {
					a.emptyState(emptyPage, bankIcon, "沒有可以當交割帳戶的帳戶", "交割帳戶要是沒有封存的台幣銀行帳戶。", nil)
					return
				}
				a.card("settle-card", func() {
					for i, c := range choices {
						line := float32(0)
						if i < len(choices)-1 {
							line = iconLine
						}
						a.listRow(listItem{key: "settle-" + c.ID, title: c.Name, icon: bankIcon, height: singleRow, line: line,
							checked: func() bool { return f.SettlementID == c.ID }, open: func() {
								f.ChooseSettlement(c.ID)
								a.settleOpen.Set(false)
								a.bump()
							}})
					}
				})
			})
		})
	})
}

func archiveText(archived bool, what string) string {
	if archived {
		return "取消封存"
	}
	return "封存" + what
}

func (a *app) openingForm() {
	ui.Dynamic(func() {
		a.rev.Get()
		t := ui.Current().Theme()
		f := a.state.OpeningForm
		if f == nil {
			return
		}
		dateProblem := ""
		if f.Tried {
			dateProblem = f.DateProblem()
		}
		a.dateField("開帳日", &f.Date, false, func() {
			f.Tried = false
			a.bump()
		}, dateProblem)
		what := "開帳日當天的餘額"
		if p := a.state.AccountPage; p != nil && p.Kind == rules.AccountInvestment {
			what = "開帳日當天全部持股的成本"
		}
		if f.Foreign() {
			what = "開帳日當天的餘額（" + screen.CurrencyName(f.Currency) + "）"
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(2))).Children(func() {
			sectionTitle(what)
			ui.Row().Style(s.Width(s.Fill)).Children(func() {
				a.amountBox(amountBox{key: "opening", label: what, box: f.Amount, active: true, bad: f.Amount.Problem() != ""})
			})
		})
		problems(f.Amount.Problem())
		formChange(f.Change, true)
	})
}

func (a *app) openingPad() {
	ui.Dynamic(func() {
		a.rev.Get()
		f := a.state.OpeningForm
		if f == nil {
			return
		}
		a.calculator(f.Amount, func(k screen.CalcKey) {
			f.Press(k)
			a.bump()
		}, f.Change.State != screen.ChangeSending, a.saveOpening)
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

func (a *app) dateField(name string, date *string, onPage bool, onChange func(), problem ...string) {
	trouble := ""
	if len(problem) > 0 {
		trouble = problem[0]
	}
	open := ui.NewSignal(false)
	month := ui.NewSignal(monthOfDate(*date))
	fill := raised
	if onPage {
		fill = surface
	}
	today := a.today()
	shift := func(days int) {
		next := screen.ShiftDay(*date, days)
		if next > today {
			return
		}
		*date = next
		onChange()
	}
	ui.Column().Key("date-"+name).Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		sectionTitle(name)
		ring := ringNone
		if trouble != "" {
			ring = ringDanger
		}
		pill := ui.Row().Style(s.Width(s.Fill), s.Height(48), s.Align(s.Center))
		if name == "開帳日" && !onPage && a.openingShake != nil {
			pill.Style(ui.LivePose(ui.AnimatedPose{X: a.openingShake}))
		}
		a.roundedBox(pill, fill, func() ringKind { return ring }, capsule).Children(func() {
			a.bareIcon("前一天", previousIcon, 20, nil, func() { shift(-1) }).Style(s.Width(48), s.Height(48))
			ui.Row().Key("date-text").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(48), s.Justify(s.Center), s.Align(s.Center), s.Pressed(s.Opacity(0.6))).
				Role(ui.RoleButton).Label(name + " " + screen.DateTitle(*date, today) + "，選擇日期").Focusable().OnClick(func() {
				month.Set(monthOfDate(*date))
				open.Set(true)
			}).Children(func() {
				ui.Text(screen.DateTitle(*date, today)).Style(s.FontSize(17), s.SingleLine(true))
			})
			a.bareIcon("後一天", nextIcon, 20, nil, func() { shift(1) }).Style(s.Width(48), s.Height(48)).Disabled(func() bool { return *date >= today })
		})
		if trouble != "" {
			ui.Text(trouble).Style(s.FontSize(13), s.TextColor(s.Palette.Danger))
		}
	})
	ui.Dialog(open, func(panel ui.Element) {
		a.dialogPanel(panel, datePickerWidth)
		a.monthPanel(month, func() string { return *date }, func(d string) {
			if d > today {
				return
			}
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

func valueLine(name, value, note, sub string, strong, line bool) {
	weight := s.FontWeight(400)
	if strong {
		weight = s.FontWeight(s.Semibold)
	}
	ui.Row().Key(name).Style(s.Width(s.Fill), s.MinHeight(tapTarget), s.Padding(4, 0), s.Align(s.Center), s.Gap(12), s.Position(s.Relative)).Children(func() {
		if line {
			ui.Row().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Height(1), s.Background(s.Palette.Border))
		}
		ui.Column().Style(s.Grow(1)).Children(func() {
			ui.Text(name).Style(s.FontSize(17))
			if note != "" {
				ui.Text(note).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			}
		})
		ui.Column().Style(s.Align(s.End), s.NoShrink(true)).Children(func() {
			ui.Text(value).Style(s.FontSize(17), weight, s.SingleLine(true))
			if sub != "" {
				ui.Text(sub).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			}
		})
	})
}

func (a *app) cashCountForm() {
	ui.Dynamic(func() {
		a.rev.Get()
		f := a.state.CashCount
		if f == nil {
			return
		}
		a.dateField("盤點日", &f.Date, false, a.bump)
		what := "實際的餘額"
		if p := a.state.AccountPage; p != nil && p.Kind == rules.AccountCash {
			what = "實際的現金"
		}
		if f.Currency != rules.HomeCurrency {
			what += "（" + screen.CurrencyName(f.Currency) + "）"
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			sectionTitle(what)
			ui.Row().Style(s.Width(s.Fill)).Children(func() {
				a.amountBox(amountBox{key: "actual", label: what, box: f.Actual, active: true, bad: f.Actual.Problem() != ""})
			})
		})
		problems(f.Actual.Problem(), f.TrialError())
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			valueLine("帳上餘額", f.BookBalance(), "", f.HomeBook(), false, false)
			note := ""
			if f.HasDifference() {
				note = "記成「未記錄的支出」"
			}
			valueLine("差額", f.Difference(), note, f.HomeDifferenceNote(), true, true)
		})
		formChange(f.Change, true)
	})
}

func (a *app) cashCountPad() {
	ui.Dynamic(func() {
		a.rev.Get()
		f := a.state.CashCount
		if f == nil {
			return
		}
		sending := f.Change.State == screen.ChangeSending
		a.calculator(f.Actual, func(k screen.CalcKey) {
			f.Press(k)
			a.bump()
		}, !sending && !f.Actual.Blank(), a.saveCashCount)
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

func (a *app) sellForm(proceedsShake, shake *ui.Animated) {
	ui.Dynamic(func() {
		a.rev.Get()
		f := a.state.SellForm
		if f == nil {
			return
		}
		a.dateField("賣出日", &f.Date, false, a.bump)
		proceedsLabel := "實收（存入 " + f.SettlementName + "）"
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			sectionTitle(proceedsLabel)
			ui.Row().Style(s.Width(s.Fill)).Children(func() {
				a.amountBox(amountBox{key: "proceeds", label: proceedsLabel, box: f.Proceeds, active: !f.CostActive, bad: f.ProceedsProblem() != "" || f.Proceeds.Problem() != "", shake: proceedsShake, choose: func() {
					f.ChooseCost(false)
					a.bump()
				}})
			})
			problems(f.ProceedsProblem(), f.Proceeds.Problem())
		})
		hint, bad := f.CostHint()
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			sectionTitle("賣掉的成本")
			ui.Row().Style(s.Width(s.Fill)).Children(func() {
				a.amountBox(amountBox{key: "cost", label: "賣掉的成本", box: f.Cost, active: f.CostActive, bad: bad || f.Cost.Problem() != "", shake: shake, choose: func() {
					f.ChooseCost(true)
					a.bump()
				}})
			})
			color := s.Palette.TextMuted
			if bad {
				color = s.Palette.Danger
			}
			ui.Text(hint).Label("成本提示").Style(s.Height(18), s.FontSize(13), s.TextColor(color))
			problems(f.Cost.Problem(), f.CostError())
		})
		note := ""
		if f.GainLoss() != screen.Unknown {
			note = "算進月收入"
		}
		valueLine("投資損益", f.GainLoss(), note, "", true, false)
		formChange(f.Change, true)
	})
}

func (a *app) sellPad() {
	ui.Dynamic(func() {
		a.rev.Get()
		f := a.state.SellForm
		if f == nil {
			return
		}
		box := f.Proceeds
		if f.CostActive {
			box = f.Cost
		}
		missing := f.CostActive && (f.Proceeds.Blank() || f.Cost.Blank())
		a.calculator(box, func(k screen.CalcKey) {
			f.Press(k)
			a.bump()
		}, f.Change.State != screen.ChangeSending && !missing, a.saveSale)
	})
}
