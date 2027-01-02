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

type accountsStage int

const (
	accountsLoading accountsStage = iota
	accountsFailed
	accountsReady
)

func (a *app) accountsStage() accountsStage {
	p := a.state.AccountsState.Accounts.Get()
	switch {
	case p.Error != "":
		return accountsFailed
	case !p.Ready:
		return accountsLoading
	}
	return accountsReady
}

func (a *app) accountsView() {
	ui.Column().Key("accounts").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		topBar("帳戶", nil, func() {
			ui.Show(func() bool {
				p := a.state.AccountsState.Accounts.Get()
				return p.Ready && p.Error == ""
			}, func() {
				a.bareIcon("新增付款帳戶", addIcon, 24, nil, func() { a.openAccountForm("") })
			})
		})
		scroll := ui.NewScrollState()
		shrinkOnScroll(scroll.Y, a.shell.capsuleMini)
		ui.ScrollView().Scrollbars(false).Key("list").TrackScroll(scroll).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Key("groups").Style(s.Width(s.Fill), s.Gap(24), s.Padding(4, pageX, 0)).Children(func() {
				ui.DynamicOn(a.accountsStage, func(stage accountsStage) {
					switch stage {
					case accountsFailed:
						ui.DynamicOn(func() string { return a.state.AccountsState.Accounts.Get().Error }, func(msg string) {
							a.emptyState(emptyPage, warningIcon, "讀不到帳戶", msg, &emptyAction{label: "重試", icon: refreshIcon, secondary: true, busy: a.shell.retrying.Get, do: a.retry})
						})
					case accountsLoading:
						a.accountsSkeleton()
					default:
						ui.Show(func() bool { return len(a.state.AccountsState.Accounts.Get().Groups) == 0 }, func() {
							a.emptyState(emptyPage, walletIcon, "還沒有付款帳戶", "新增現金或銀行帳戶後，就能記第 1 筆。",
								&emptyAction{label: "新增付款帳戶", do: func() { a.openAccountForm("") }})
						})
						ui.ForStore(func() []screen.AccountGroup { return a.state.AccountsState.Accounts.Get().Groups }, func(g screen.AccountGroup) string { return g.Label }, func(gSt *ui.Store[screen.AccountGroup]) {
							label := gSt.Peek().Label
							rows := gSt.SelectFunc(func(g *screen.AccountGroup) []screen.AccountRow { return g.Rows }, nil)
							a.accountGroupStore(label, rows.Get)
						})
						ui.Show(func() bool { return len(a.state.AccountsState.Accounts.Get().Archived) > 0 }, func() {
							a.card("archived-row", func() {
								a.accountRowStatic("archived", "已封存", func() string { return fmt.Sprint(len(a.state.AccountsState.Accounts.Get().Archived)) }, archiveIcon, func() {
									a.accounts.archivedOpen.Set(true)
								})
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

func (a *app) accountGroupStore(label string, rows func() []screen.AccountRow) {
	ui.Column().Key("group-"+label).Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		if label != "" {
			sectionTitle(label).Style(s.FontWeight(s.Semibold))
		}
		a.card("card-"+label, func() {
			ui.ForStore(rows, func(r screen.AccountRow) string { return r.ID }, func(rSt *ui.Store[screen.AccountRow]) {
				id := rSt.Peek().ID
				a.accountRowStore(rSt, notLast(rows, func(r screen.AccountRow) string { return r.ID }, id), func() { a.openAccount(id) })
			})
		})
	})
}

func (a *app) accountRowStatic(id, name string, amount func() string, icon *ui.SVG, open func()) {
	label := func() string { return name + "，" + amount() }
	ui.Row().Key("account-"+id).Style(s.Width(s.Fill), s.Height(singleRow), s.NoShrink(true), s.Padding(0, 12, 0, 16), s.Align(s.Center), s.Gap(12), s.Position(s.Relative),
		s.Pressed(s.Opacity(0.6))).Role(ui.RoleButton).Label(label).Focusable().OnClick(open).Children(func() {
		ui.Icon(icon).Style(s.FontSize(24), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			ui.Text(name).Style(s.FontSize(17), s.FontWeight(s.Medium), s.SingleLine(true))
		})
		ui.Column().Style(s.Align(s.End), s.NoShrink(true)).Children(func() {
			ui.Text(amount).Style(s.FontSize(17), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
		})
		ui.Icon(nextIcon).Style(s.FontSize(18), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
	})
}

func (a *app) accountRowStore(rSt *ui.Store[screen.AccountRow], line func() bool, open func()) {
	id := rSt.Peek().ID
	name := rSt.Select(func(r *screen.AccountRow) string { return r.Name })
	kind := rSt.Select(func(r *screen.AccountRow) rules.AccountKind { return r.Kind })
	amount := rSt.Select(func(r *screen.AccountRow) string { return r.Amount })
	sub := rSt.Select(func(r *screen.AccountRow) string { return r.Sub })
	note := rSt.Select(func(r *screen.AccountRow) string { return r.Note })
	height := func() float32 {
		if note.Get() != "" || sub.Get() != "" {
			return accountRowTall
		}
		return singleRow
	}
	leaving := func() bool { return id != "" && a.accounts.leaving.Get() == id }
	label := func() string {
		var b strings.Builder
		b.WriteString(name.Get())
		for _, part := range []string{amount.Get(), sub.Get()} {
			if part != "" {
				b.WriteString("，")
				b.WriteString(part)
			}
		}
		return b.String()
	}
	ui.Column().Key("leave-"+id).Style(s.Width(s.Fill), s.Overflow(s.Clip), s.NoShrink(true),
		s.Height(func() s.Length {
			if leaving() {
				return s.Px(0)
			}
			return s.Px(height())
		}),
		ui.Animate(&ui.Transition{Animation: motion("row-collapse").animation(), Height: true})).Children(func() {
		ui.Row().Key("account-"+id).Style(s.Width(s.Fill), s.Height(func() s.Length { return s.Px(height()) }), s.NoShrink(true),
			s.Padding(0, 12, 0, 16), s.Align(s.Center), s.Gap(12), s.Position(s.Relative),
			s.Opacity(func() float32 {
				if leaving() {
					return 0
				}
				return 1
			}),
			ui.Animate(&ui.Transition{Animation: motion("row-fade-out").animation(), Opacity: true}),
			s.Pressed(s.Opacity(0.6))).Role(ui.RoleButton).Label(label).Focusable().OnClick(open).Children(func() {
			ui.Icon(func() *ui.SVG { return accountIcon(kind.Get()) }).Style(s.FontSize(24), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
				ui.Text(name.Get).Style(s.FontSize(17), s.FontWeight(s.Medium), s.SingleLine(true))
				ui.Show(func() bool { return note.Get() != "" }, func() {
					ui.Text(note.Get).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
			})
			ui.Column().Style(s.Align(s.End), s.NoShrink(true)).Children(func() {
				ui.Text(amount.Get).Style(s.FontSize(17), s.SingleLine(true))
				ui.Show(func() bool { return sub.Get() != "" }, func() {
					ui.Text(sub.Get).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
			})
			ui.Icon(nextIcon).Style(s.FontSize(18), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.Show(line, func() { hairline(iconLine) })
		})
	})
}

func (a *app) openAccount(id string) {
	a.state.OpenAccount(id)
	a.reloadAccount(id)
}

func (a *app) closeAccount() {
	a.state.Reads.Account.Cancel()
	a.accounts.retries.supersede()
	a.state.CloseAccount()
}

func (a *app) openAccountForm(id string) {
	a.state.CloseAccountForms()
	a.accounts.formAccount = id
	a.state.OpenAccountForm(id)
	a.accounts.pad.Set(false)
}

func (a *app) closeAccountForm() {
	a.state.CloseAccountForms()
	a.accounts.settleOpen.Set(false)
}

func (a *app) accountPages() {
	ui.Show(a.accounts.archivedOpen.Get, func() {
		a.pushPage("archived-page", "已封存", func() { a.accounts.archivedOpen.Set(false) }, nil, func() {
			ui.ScrollView().Scrollbars(false).Key("archived-list").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(4, pageX, 0)).Children(func() {
					a.accountGroupStore("", func() []screen.AccountRow { return a.state.AccountsState.Accounts.Get().Archived })
				})
				floatClearanceSpace()
			})
		})
	})
	ui.DynamicOn(a.state.AccountPageID, func(id string) {
		if id != "" {
			a.accountPage(id)
		}
	})
	ui.DynamicOn(a.state.AccountsState.AccountForm.Get, func(f *screen.AccountForm) {
		if f == nil {
			return
		}
		title := "新增付款帳戶"
		if f.Editing() {
			title = "帳戶設定"
		}
		a.pushPage("account-form", title, a.closeAccountForm, nil, func() { a.accountForm(f) })
	})
	ui.Show(a.accounts.settleOpen.Get, func() {
		a.pushPage("settle-page", "交割帳戶", func() { a.accounts.settleOpen.Set(false) }, nil, a.settlementPicker)
	})
	a.archiveDialog()
	a.accountCurrencyDialog()
}

func (a *app) accountPage(id string) {
	page := a.state.AccountsState.AccountPage.Get
	title := func() string {
		if p := page(); p != nil {
			return p.Name
		}
		return ""
	}
	scroll := ui.NewScrollState()
	compact := ui.NewSignal(false)
	shrinkOnScroll(scroll.Y, compact)
	a.pushPageOf("account-page", title, a.closeAccount, func() {
		a.bareIcon("帳戶設定", slidersIcon, 24, nil, func() { a.openAccountForm(id) })
	}, func() {
		ui.Box().Key("account-body").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Position(s.Relative)).Children(func() {
			ui.ScrollView().Scrollbars(false).Key("account-scroll").TrackScroll(scroll).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Show(func() bool { return page() != nil }, func() {
					ui.Column().Key("balance").Style(s.Width(s.Fill), s.Padding(8, pageX, 24), s.Gap(4)).Children(func() {
						ui.Text(func() string {
							if p := page(); p != nil {
								return p.Label
							}
							return ""
						}).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
						ui.Text(func() string {
							if p := page(); p != nil {
								return p.Big
							}
							return ""
						}).Style(s.FontSize(28), s.FontWeight(s.Bold), s.SingleLine(true))
						ui.Show(func() bool { p := page(); return p != nil && p.Small != "" }, func() {
							ui.Text(func() string {
								if p := page(); p != nil {
									return p.Small
								}
								return ""
							}).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
						})
					})
					ui.DynamicOn(func() string {
						if p := page(); p != nil {
							return p.Error
						}
						return ""
					}, func(msg string) {
						if msg != "" {
							a.emptyState(emptyPage, warningIcon, "讀不到這個帳戶的交易", msg, &emptyAction{label: "重試", icon: refreshIcon, secondary: true, busy: a.accounts.retries.busy.Get, do: a.retryAccount})
						}
					})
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
			ui.DynamicOn(func() bool {
				p := page()
				return p != nil && len(p.Actions) > 0
			}, func(hasActions bool) {
				if !hasActions {
					return
				}
				p := ui.Untrack(page)
				if p == nil {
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
}

func (a *app) openOpening() {
	a.state.CloseAccountSheets()
	a.state.OpenOpening(ui.Untrack(a.state.AccountPageID))
}

func (a *app) accountSheetKey() string {
	switch {
	case a.state.AccountsState.CashCount.Get() != nil:
		return "cash-count"
	case a.state.AccountsState.OpeningForm.Get() != nil:
		return "opening"
	case a.state.AccountsState.SellForm.Get() != nil:
		return "sell"
	}
	return ""
}

func (a *app) accountSheets() {
	ui.Watch(func() screen.CashCountTrial {
		if f := a.state.AccountsState.CashCount.Get(); f != nil {
			return f.UnaskedTrial()
		}
		return screen.CashCountTrial{}
	}, func(t, _ screen.CashCountTrial) {
		if t.AccountID != "" {
			if trial, ok := a.state.CashCountWanted(); ok {
				a.tryCashCount(trial)
			}
		}
	})
	ui.Watch(func() screen.SaleTrial {
		if f := a.state.AccountsState.SellForm.Get(); f != nil {
			return f.UnaskedTrial()
		}
		return screen.SaleTrial{}
	}, func(t, _ screen.SaleTrial) {
		if t.AccountID != "" {
			if trial, ok := a.state.SellCostWanted(); ok {
				a.readSaleCost(trial)
			}
		}
	})
	ui.Watch(a.state.TodayRatesWatchKey, func(wanted, _ string) {
		if wanted != "" {
			for _, c := range a.state.TodayRatesWanted() {
				a.readTodayRate(c)
			}
		}
	})
	closeSheet := func() {
		if !a.accounts.askingDelete.Peek() && !a.accounts.dateDialogOpen {
			a.state.CloseAccountSheets()
		}
	}
	ui.DynamicOn(a.accountSheetKey, func(key string) {
		switch key {
		case "cash-count":
			f := a.state.AccountsState.CashCount.Peek()
			if f == nil {
				return
			}
			var trailing func()
			if f.Editing() {
				trailing = func() {
					a.bareIcon("刪除這次盤點", deleteIcon, 22, a.color(func(r roles) s.Color { return r.Danger }), func() { a.accounts.askingDelete.Set(true) })
				}
			}
			a.bottomSheetOf(sheetSpec{
				title: "盤點", close: closeSheet, trailing: trailing,
				body:   func() { a.cashCountForm(f) },
				footer: func() { a.cashCountPad(f) },
			})
			a.countDeleteDialog()
		case "opening":
			f := a.state.AccountsState.OpeningForm.Peek()
			if f == nil {
				return
			}
			title := "期初餘額"
			if p := a.state.AccountsState.AccountPage.Peek(); p != nil {
				title = screen.OpeningLabel(p.Kind)
			}
			a.accounts.openingShake = ui.NewAnimated(0, ui.Animation{})
			a.bottomSheetOf(sheetSpec{
				title: title, close: closeSheet,
				body:   func() { a.openingForm(f) },
				footer: func() { a.openingPad(f) },
			})
		case "sell":
			f := a.state.AccountsState.SellForm.Peek()
			if f == nil {
				return
			}
			proceeds, cost := ui.NewAnimated(0, ui.Animation{}), ui.NewAnimated(0, ui.Animation{})
			a.accounts.saleShakes = [2]*ui.Animated{proceeds, cost}
			a.bottomSheetOf(sheetSpec{
				title: "賣出", close: closeSheet,
				body:   func() { a.sellForm(f, proceeds, cost) },
				footer: func() { a.sellPad(f) },
			})
		}
	})
}

func (a *app) accountForm(f *screen.AccountForm) {
	ui.ScrollView().Scrollbars(false).Key("account-form-scroll").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(16), s.Padding(8, pageX, 24)).Children(func() {
			a.accountNameField(f)
			if f.Editing() {
				a.accountSettingsRows(f)
			} else {
				a.newAccountFields(f)
			}
		})
	})
	sending := func() bool { return f.Change.Get().State == screen.ChangeSending }
	ui.Show(func() bool { return !f.Editing() && a.accounts.pad.Get() }, func() {
		panel := ui.Column().Key("opening-pad").Style(s.Width(s.Fill), s.Gap(8), s.Padding(bottomPad(0, 0)),
			ui.Animate(enterExit("slide-in", "pad-out", ui.Transition{Pose: true})), s.Enter(s.TranslatePercent(0, 100)), s.Exit(s.TranslatePercent(0, 100)))
		a.dragToDismiss(panel, func() { a.accounts.pad.Set(false) })
		a.rounded(panel, surface, sheetRadius, sheetRadius, 0, 0).Children(func() {
			ui.Row().Key("pad-grabber").Style(s.Width(s.Fill), s.Height(20), s.Justify(s.Center), s.Align(s.Center)).
				Role(ui.RoleButton).Label("收起計算機").Focusable().OnClick(func() { a.accounts.pad.Set(false) }).Children(func() {
				a.roundedBox(ui.Row().Style(s.Width(36), s.Height(5)), func(r roles) s.Color { return r.TextMuted }, nil, capsule)
			})
			a.calculator(func() *screen.Calculator { return f.Opening }, f.Press, func() bool { return !sending() }, func() { a.accounts.pad.Set(false) }, nil)
		})
	})
	ui.Show(func() bool { return f.Editing() || !a.accounts.pad.Get() }, func() {
		ui.Column().Key("account-save").Style(s.Width(s.Fill), s.Gap(8), s.Padding(bottomPad(8, 0))).Children(func() {
			formChangeOf(f.Change)
			ui.Row().Style(s.Width(s.Fill)).Children(func() {
				a.pillOf(saveText(f.Editing()), pillPrimary, false, func() bool { return sending() || !f.CanSave() }, a.saveAccount)
			})
		})
	})
}

func (a *app) accountNameField(f *screen.AccountForm) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		sectionTitle("名稱")
		a.field(f.Name, fieldSpec{label: "名稱", placeholder: "例如：玉山", bad: f.NameTaken}).ReturnKey(ui.ReturnDone).OnFocus(func(on bool) {
			if on {
				a.accounts.pad.Set(false)
			}
		})
		ui.Text(func() string {
			if f.NameTaken() {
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
			segs = append(segs, segment{
				key:   string(k),
				label: screen.KindName(k),
				on:    func() bool { return f.Kind.Get() == k },
				pick:  func() { f.ChooseKind(k) },
			})
		}
		a.segmented("種類", func() float32 { return (ui.Current().Size().Get().Width - 2*pageX - 8) / 4 }, segs)
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		sectionTitle("幣別")
		locked := func() bool { return f.Kind.Get() == rules.AccountInvestment }
		a.formButtonOf(
			"currency",
			func() string { c := f.Currency.Get(); return "幣別 " + c + " " + screen.CurrencyName(c) },
			func() string { c := f.Currency.Get(); return c + "　" + screen.CurrencyName(c) },
			nil,
			func() bool { return !locked() },
			func() {
				if ui.Untrack(locked) {
					return
				}
				a.accounts.pad.Set(false)
				idx := 0
				cur := f.Currency.Peek()
				for i, c := range rules.Currencies {
					if c == cur {
						idx = i
					}
				}
				a.accounts.wheel.Set(idx)
				a.accounts.currencyOpen.Set(true)
			},
		)
		ui.Text(func() string {
			if locked() {
				return "投資帳戶只能用新台幣"
			}
			return "建立後不能改"
		}).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
	})
	openingLabel := func() string {
		k := f.Kind.Get()
		c := f.Currency.Get()
		label := screen.OpeningLabel(k)
		if k != rules.AccountInvestment && c != rules.HomeCurrency {
			label += "（" + screen.CurrencyName(c) + "）"
		}
		return label
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Text(openingLabel).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			a.amountBox(amountBox{
				key:     "opening-amount",
				labelFn: openingLabel,
				box:     func() *screen.Calculator { return f.Opening },
				onPage:  true,
				bad:     func() bool { return f.Opening.Problem() != "" },
				active:  a.accounts.pad.Get,
				choose:  func() { a.accounts.pad.Set(true) },
			})
		})
		problemsOf(f.Opening.Problem)
	})
	a.dateField("開帳日", f.OpeningDate, true, nil, nil)
	ui.Show(func() bool { return f.Kind.Get() == rules.AccountInvestment }, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			sectionTitle("交割帳戶")
			name := func() string {
				if n := f.SettlementName.Get(); n != "" {
					return n
				}
				return "沒有台幣銀行帳戶"
			}
			a.formButtonOf("settlement", func() string { return "交割帳戶 " + name() }, name, bankIcon, func() bool { return true }, func() {
				a.accounts.pad.Set(false)
				a.accounts.settleOpen.Set(true)
			})
		})
	})
}

func (a *app) formButtonOf(key string, label, text func() string, icon *ui.SVG, chevron func() bool, act func()) {
	a.rounded(ui.Row().Key("button-"+key).Style(s.Width(s.Fill), s.Height(48), s.Padding(0, 12), s.Gap(12), s.Align(s.Center), s.Pressed(s.Opacity(0.6))), surface, inputRadius).
		Role(ui.RoleButton).Label(label).Focusable().OnClick(act).Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.FontSize(24), s.TextColor(s.Palette.TextMuted))
		}
		ui.Text(text).Style(s.Grow(1), s.FontSize(17), s.SingleLine(true))
		ui.Show(chevron, func() {
			ui.Icon(nextIcon).Style(s.FontSize(18), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func (a *app) accountSettingsRows(f *screen.AccountForm) {
	type row struct {
		label string
		value func() string
		open  func()
	}
	rows := []row{
		{"種類", f.KindName, nil},
		{"幣別", func() string { c := f.Currency.Get(); return c + " " + screen.CurrencyName(c) }, nil},
		{screen.OpeningLabel(f.Kind.Peek()), f.OpeningText.Get, a.openOpening},
	}
	if f.Kind.Peek() == rules.AccountInvestment {
		rows = append(rows, row{"交割帳戶", f.SettlementName.Get, nil})
	}
	a.card("settings-rows", func() {
		for i, r := range rows {
			el := ui.Row().Key("setting-"+r.label).Style(s.Width(s.Fill), s.Height(formRow), s.Padding(0, 12, 0, 16), s.Gap(12), s.Align(s.Center), s.Position(s.Relative)).
				Role(ui.RoleButton).Label(func() string { return r.label + " " + r.value() })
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
	sending := func() bool { return f.Change.Get().State == screen.ChangeSending }
	archived := f.Archived.Get
	label := func() string {
		if archived() {
			return "取消封存"
		}
		return "封存這個帳戶"
	}
	icon := func() *ui.SVG {
		if archived() {
			return unarchiveIcon
		}
		return archiveIcon
	}
	a.rounded(ui.Row().Key("archive").Style(s.Width(s.Fill), s.Height(50), s.Justify(s.Center), s.Align(s.Center), s.Gap(8), s.Margin(8, 0, 0),
		s.Pressed(s.Opacity(0.8)), s.Disabled(s.Opacity(0.4))), surface, capsule).
		Role(ui.RoleButton).Label(label).Disabled(sending).Focusable().OnClick(func() {
		if ui.Untrack(sending) {
			return
		}
		if f.Archived.Peek() {
			a.archiveAccount(false)
			return
		}
		a.accounts.askingArch.Set(true)
	}).Children(func() {
		color := a.color(func(r roles) s.Color {
			if archived() {
				return r.Accent
			}
			return r.Danger
		})
		ui.Icon(icon).Style(s.FontSize(20), s.TextColor(color))
		ui.Text(label).Style(s.FontSize(17), s.FontWeight(s.Semibold), s.TextColor(color))
	})
}

func (a *app) archiveDialog() {
	ui.Dialog(a.accounts.askingArch, func(panel ui.Element) {
		name := "這個帳戶"
		if f := a.state.AccountsState.AccountForm.Peek(); f != nil {
			name = "「" + f.Name.Peek() + "」"
		}
		a.dialogPanel(panel, dialogWidth)
		dialogTitle("封存" + name + "？")
		ui.Text("封存後記帳頁不能再選這個帳戶，舊交易照常顯示。").Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Margin(4, 0, 0)).Children(func() {
			a.pill("取消", false, false, nil, func() { a.accounts.askingArch.Set(false) })
			a.pill("封存", false, true, nil, func() {
				a.accounts.askingArch.Set(false)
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
	a.currencyWheel(a.accounts.currencyOpen, a.accounts.wheel, func() []screen.Choice { return choices }, func(id string) {
		if f := a.state.AccountsState.AccountForm.Peek(); f != nil {
			f.ChooseCurrency(id)
		}
	})
}

func (a *app) settlementPicker() {
	f := a.state.AccountsState.AccountForm.Peek()
	if f == nil {
		return
	}
	sel := ui.NewSelector(f.SettlementID)
	choices := f.SettlementChoices()
	ui.ScrollView().Scrollbars(false).Key("settle-list").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(8, pageX, 24)).Children(func() {
			if len(choices) == 0 {
				a.emptyState(emptyPage, bankIcon, "沒有可以當交割帳戶的帳戶", "交割帳戶要是沒有封存的台幣銀行帳戶。", nil)
				return
			}
			a.card("settle-card", func() {
				ui.ForStore(choices, func(c screen.Choice) string { return c.ID }, func(st *ui.Store[screen.Choice]) {
					id := st.Peek().ID
					name := st.Select(func(c *screen.Choice) string { return c.Name })
					line := float32(0)
					if choices[len(choices)-1].ID != id {
						line = iconLine
					}
					a.listRow(listItem{
						key: "settle-" + id, titleFn: name.Get, icon: bankIcon, height: singleRow, line: line,
						checked: func() bool { return sel.Is(id) },
						open: func() {
							f.ChooseSettlement(id)
							a.accounts.settleOpen.Set(false)
						},
					})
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

func (a *app) openingForm(f *screen.OpeningForm) {
	t := ui.Untrack(ui.Current().Theme)
	dateProblem := func() string {
		if f.Tried.Get() {
			return f.DateProblem()
		}
		return ""
	}
	a.dateField("開帳日", f.Date, false, func() { f.Tried.Set(false) }, dateProblem)
	what := "開帳日當天的餘額"
	if p := a.state.AccountsState.AccountPage.Peek(); p != nil && p.Kind == rules.AccountInvestment {
		what = "開帳日當天全部持股的成本"
	}
	if f.Foreign() {
		what = "開帳日當天的餘額（" + screen.CurrencyName(f.Currency) + "）"
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(2))).Children(func() {
		sectionTitle(what)
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			a.amountBox(amountBox{
				key:    "opening",
				label:  what,
				box:    func() *screen.Calculator { return f.Amount },
				active: func() bool { return true },
				bad:    func() bool { return f.Amount.Problem() != "" },
			})
		})
	})
	problemsOf(f.Amount.Problem)
	formChangeOf(f.Change)
}

func (a *app) openingPad(f *screen.OpeningForm) {
	a.calculator(
		func() *screen.Calculator { return f.Amount },
		f.Press,
		func() bool { return f.Change.Get().State != screen.ChangeSending },
		a.saveOpening,
		nil,
	)
}

func problemsOf(lines ...func() string) {
	for _, line := range lines {
		ui.Show(func() bool { return line() != "" }, func() {
			ui.Text(line).Style(s.FontSize(13), s.TextColor(s.Palette.Danger))
		})
	}
}

func formChangeOf(change *ui.Signal[screen.FormChange]) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Show(func() bool { return change.Get().State == screen.ChangeFailed }, func() {
		ui.Text(func() string { return "沒有存成：" + change.Get().Error }).Style(s.TextColor(s.Palette.Danger))
	})
	ui.Show(func() bool { return change.Get().State == screen.ChangeSending }, func() {
		ui.Row().Style(s.Gap(t.Space(2)), s.Align(s.Center)).Children(func() {
			ui.Spinner().Label("送出中")
			ui.Text("送出中").Style(s.TextColor(s.Palette.TextMuted))
		})
	})
}

func (a *app) dateField(name string, date *ui.Signal[string], onPage bool, onChange func(), problem func() string) {
	a.dateFieldUpTo(name, date, onPage, true, a.state.Today, onChange, problem)
}

func (a *app) dateFieldUpTo(name string, date *ui.Signal[string], onPage, heading bool, latest func() string, onChange func(), problem func() string) {
	open := ui.NewSignal(false)
	month := ui.NewSignal(monthOfDate(date.Peek()))
	ui.Watch(open.Get, func(on, _ bool) { a.accounts.dateDialogOpen = on })
	ui.OnCleanup(func() { a.accounts.dateDialogOpen = false })
	fill := raised
	if onPage {
		fill = surface
	}
	today := a.state.Today
	beyond := func(d string) bool { return latest != nil && d > ui.Untrack(latest) }
	shift := func(days int) {
		next := screen.ShiftDay(date.Peek(), days)
		if beyond(next) {
			return
		}
		date.Set(next)
		if onChange != nil {
			onChange()
		}
	}
	trouble := func() string {
		if problem == nil {
			return ""
		}
		return problem()
	}
	ui.Column().Key("date-"+name).Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		if heading {
			sectionTitle(name)
		}
		pill := ui.Row().Style(s.Width(s.Fill), s.Height(48), s.Align(s.Center))
		if name == "開帳日" && !onPage && a.accounts.openingShake != nil {
			pill.Style(ui.LivePose(ui.AnimatedPose{X: a.accounts.openingShake}))
		}
		a.roundedBox(pill, fill, func() ringKind {
			if trouble() != "" {
				return ringDanger
			}
			return ringNone
		}, capsule).Children(func() {
			a.bareIcon("前一天", previousIcon, 20, nil, func() { shift(-1) }).Key("prev-day-"+name).Style(s.Width(48), s.Height(48))
			ui.Row().Key("date-text-"+name).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(48), s.Justify(s.Center), s.Align(s.Center), s.Pressed(s.Opacity(0.6))).
				Role(ui.RoleButton).Label(func() string { return name + " " + screen.DateTitle(date.Get(), today()) + "，選擇日期" }).Focusable().OnClick(func() {
				month.Set(monthOfDate(date.Peek()))
				open.Set(true)
			}).Children(func() {
				ui.Text(func() string { return screen.DateTitle(date.Get(), today()) }).Style(s.FontSize(17), s.SingleLine(true))
			})
			a.bareIcon("後一天", nextIcon, 20, nil, func() { shift(1) }).Key("next-day-"+name).Style(s.Width(48), s.Height(48)).Disabled(func() bool { return latest != nil && date.Get() >= latest() })
		})
		ui.Show(func() bool { return trouble() != "" }, func() {
			ui.Text(trouble).Style(s.FontSize(13), s.TextColor(s.Palette.Danger))
		})
	})
	ui.Dialog(open, func(panel ui.Element) {
		a.dialogPanel(panel, datePickerWidth)
		a.monthPanel(month, date.Get, func(d string) {
			if beyond(d) {
				return
			}
			date.Set(d)
			open.Set(false)
			if onChange != nil {
				onChange()
			}
		})
	})
}

func monthOfDate(date string) string {
	if len(date) < 7 {
		return date
	}
	return date[:7]
}

func valueLineOf(name string, value, note, sub func() string, strong, line bool) {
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
			if note != nil {
				ui.Show(func() bool { return note() != "" }, func() {
					ui.Text(note).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				})
			}
		})
		ui.Column().Style(s.Align(s.End), s.NoShrink(true)).Children(func() {
			ui.Text(value).Style(s.FontSize(17), weight, s.SingleLine(true))
			if sub != nil {
				ui.Show(func() bool { return sub() != "" }, func() {
					ui.Text(sub).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
			}
		})
	})
}

func (a *app) cashCountForm(f *screen.CashCountForm) {
	a.dateField("盤點日", f.Date, false, nil, nil)
	label := func() string {
		what := "實際的餘額"
		if p := a.state.AccountsState.AccountPage.Get(); p != nil && p.Kind == rules.AccountCash {
			what = "實際的現金"
		}
		if c := f.Actual.Currency.Get(); c != rules.HomeCurrency {
			return what + "（" + screen.CurrencyName(c) + "）"
		}
		return what
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			a.amountBox(amountBox{
				key:     "actual",
				labelFn: label,
				box:     func() *screen.Calculator { return f.Actual },
				active:  func() bool { return true },
				bad:     func() bool { return f.Actual.Problem() != "" },
			})
		})
	})
	problemsOf(f.Actual.Problem, f.TrialError)
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		valueLineOf("帳上餘額", f.BookBalance, nil, f.HomeBook, false, false)
		valueLineOf("差額", f.Difference, func() string {
			if f.HasDifference() {
				return "記成「未記錄的支出」"
			}
			return ""
		}, f.HomeDifferenceNote, true, true)
	})
	formChangeOf(f.Change)
}

func (a *app) cashCountPad(f *screen.CashCountForm) {
	a.calculator(
		func() *screen.Calculator { return f.Actual },
		f.Press,
		func() bool { return f.Change.Get().State != screen.ChangeSending && !f.Actual.Blank() },
		a.saveCashCount,
		nil,
	)
}

func (a *app) countDeleteDialog() {
	a.confirmDialog(a.accounts.askingDelete, "刪除這次盤點？", "刪除後，盤點的差額不再記入帳上。", "不刪除", "刪除", func() {
		a.accounts.askingDelete.Set(false)
	}, func() {
		a.accounts.askingDelete.Set(false)
		a.platform.Haptic(HapticWarning)
		a.deleteCashCount()
	})
}

func (a *app) sellForm(f *screen.SellForm, proceedsShake, shake *ui.Animated) {
	a.dateField("賣出日", f.Date, false, nil, nil)
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Text(f.ProceedsLabel).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			a.amountBox(amountBox{
				key:     "proceeds",
				labelFn: f.ProceedsLabel,
				box:     func() *screen.Calculator { return f.Proceeds },
				active:  func() bool { return !f.CostActive.Get() },
				bad:     func() bool { return f.ProceedsProblem() != "" || f.Proceeds.Problem() != "" },
				shake:   proceedsShake,
				choose:  func() { f.ChooseCost(false) },
			})
		})
		problemsOf(f.ProceedsProblem, f.Proceeds.Problem)
	})
	costBad := func() bool {
		_, bad := f.CostHint()
		return bad
	}
	costHintText := func() string {
		hint, _ := f.CostHint()
		return hint
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		sectionTitle("賣掉的成本")
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			a.amountBox(amountBox{
				key:    "cost",
				label:  "賣掉的成本",
				box:    func() *screen.Calculator { return f.Cost },
				active: f.CostActive.Get,
				bad:    func() bool { return costBad() || f.Cost.Problem() != "" },
				shake:  shake,
				choose: func() { f.ChooseCost(true) },
			})
		})
		ui.Text(costHintText).Label("成本提示").Style(s.Height(18), s.FontSize(13), s.TextColor(a.color(func(r roles) s.Color {
			if costBad() {
				return r.Danger
			}
			return r.TextMuted
		})))
		problemsOf(f.Cost.Problem, f.CostError)
	})
	valueLineOf("投資損益", f.GainLoss, func() string {
		if f.GainLoss() != screen.Unknown {
			return "算進月收入"
		}
		return ""
	}, nil, true, false)
	formChangeOf(f.Change)
}

func (a *app) sellPad(f *screen.SellForm) {
	a.calculator(
		func() *screen.Calculator {
			if f.CostActive.Get() {
				return f.Cost
			}
			return f.Proceeds
		},
		f.Press,
		func() bool {
			missing := f.CostActive.Get() && (f.Proceeds.Blank() || f.Cost.Blank())
			return f.Change.Get().State != screen.ChangeSending && !missing
		},
		a.saveSale,
		nil,
	)
}
