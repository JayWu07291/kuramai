package main

import (
	"strconv"

	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const budgetBar = 6

func (a *app) budgetPages() {
	ui.Show(a.state.BudgetOpen, a.budgetPage)
	ui.DynamicOn(a.state.BudgetState.BudgetForm.Get, func(f *screen.BudgetForm) {
		if f == nil {
			return
		}
		a.stats.totalShake = ui.NewAnimated(0, ui.Animation{})
		a.pushPage("budget-form", "設定預算", a.state.CloseBudgetForm, nil, func() { a.budgetForm(f) })
		a.confirmDialog(a.stats.askingDelete, "刪除預算？", "", "取消", "刪除",
			func() { a.stats.askingDelete.Set(false) },
			func() {
				a.stats.askingDelete.Set(false)
				a.sendSaved("已刪除")(a.state.BudgetDelete())
			})
	})
}

func (a *app) budgetPage() {
	view := a.state.BudgetView
	a.pushPage("budget-page", "預算", a.state.CloseBudget, func() {
		ui.Show(func() bool { return view().Stage == screen.StatsReady }, func() {
			a.bareIcon("設定預算", pencilIcon, 22, nil, a.state.OpenBudgetForm)
		})
	}, func() {
		a.statsPageScroll("budget-scroll", func() {
			ui.DynamicOn(func() screen.StatsStage { return view().Stage }, func(stage screen.StatsStage) {
				switch stage {
				case screen.StatsLoading:
					ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(8, pageX, 0), s.Gap(24)).Children(func() {
						a.bone("stepper", 0, tapTarget, capsule, surface, s.Width(s.Fill))
						a.bone("ring", ringSize, ringSize, circle, surface)
					})
				case screen.StatsFailed:
					a.emptyState(emptyPage, warningIcon, "讀不到預算", ui.Untrack(view).Error,
						&emptyAction{label: "重試", icon: refreshIcon, secondary: true, busy: a.stats.retries.busy.Get, do: a.retryStats})
				case screen.StatsEmpty:
					a.budgetStepper()
					a.emptyState(emptyPage, budgetIcon, "還沒有預算", "設定每月的總預算後，首頁和統計會顯示還能花多少。",
						&emptyAction{label: "設定預算", do: a.state.OpenBudgetForm})
				default:
					a.budgetReady(view)
				}
			})
		})
	})
}

func (a *app) budgetStepper() {
	st := a.state.BudgetStepper
	ui.Column().Key("budget-stepper").Style(s.Width(s.Fill), s.Padding(8, pageX, 0)).Children(func() {
		a.stepper("budget-month", func() string { return st().Label }, func() string { return "上個月" }, func() string { return "下個月" },
			func() bool { return !st().CanPrev }, func() bool { return !st().CanNext }, func(d int) {
				a.stats.budgetStep = float32(d)
				a.state.StepBudget(d)
			})
	})
}

func (a *app) budgetReady(view func() screen.BudgetView) {
	c := ui.Current()
	ring := func() screen.BudgetRing { return view().Ring }
	a.budgetStepper()
	place := []s.Attr{s.Width(s.Fill), s.Justify(s.Center), s.Padding(24, 0, 0)}
	if a.stats.budgetStep != 0 {
		place = append(place, daySlide(a.stats.budgetStep)...)
		a.stats.budgetStep = 0
	}
	ui.Row().Key("budget-ring-place").Style(place...).Children(func() {
		used := ui.AnimateTo(func() float32 { return ring().Used }, motion("indicator").animation())
		el := ui.Column().Key("budget-ring").Style(s.Width(ringSize), s.Height(ringSize), s.Justify(s.Center), s.Align(s.Center)).
			Role(ui.RoleImage).Label(func() string { return ring().Label + " " + ring().Big })
		el.Draw(func(p *ui.Painter, box ui.Rect) {
			a.paintRing(p, box, ringPaint{length: used.Peek(), budget: 1, over: ui.Untrack(ring).Over, empty: true})
		})
		ui.Effect(func() {
			used.Get()
			ring()
			a.shell.look.Get()
			c.Theme()
			el.Repaint()
		})
		el.Children(func() {
			ui.Text(func() string { return ring().Label }).Style(s.Height(18), s.FontSize(13), nearLabel(func() bool { return ring().Near }))
			ui.Text(func() string { return ring().Big }).Style(s.Height(34), s.Margin(4, 0, 0), s.FontSize(28), s.FontWeight(s.Bold), s.SingleLine(true),
				s.TextColor(a.color(func(r roles) s.Color {
					if ring().Over {
						return r.Danger
					}
					return r.Text
				})))
			ui.Text(func() string { return ring().Small }).Style(s.Height(18), s.Margin(4, 0, 0), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		})
	})
	ui.Text(func() string { return view().Line }).Style(s.Width(s.Fill), s.Padding(16, pageX, 0), s.TextAlign(s.Center), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	ui.Show(func() bool { return len(view().Rows) > 0 }, func() {
		ui.Column().Key("budget-rows").Style(s.Width(s.Fill), s.Padding(24, pageX, 0), s.Gap(8)).Children(func() {
			ui.Text("主類別的預算").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
			a.card("budget-card", func() {
				rows := func() []screen.BudgetRow { return view().Rows }
				ui.For(rows, func(r screen.BudgetRow) string { return r.ID }, func(r screen.BudgetRow) {
					a.budgetRow(r, lineUnlessLast(rows, func(x screen.BudgetRow) string { return x.ID }, r.ID, iconLine))
				})
			})
		})
	})
	ui.Show(func() bool { return len(view().Others) > 0 }, func() {
		ui.Column().Key("budget-others").Style(s.Width(s.Fill), s.Padding(24, pageX, 0), s.Gap(8)).Children(func() {
			ui.Text("沒有預算").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
			a.card("others-card", func() {
				rows := func() []screen.StatsRow { return view().Others }
				ui.For(rows, func(r screen.StatsRow) string { return r.ID }, func(r screen.StatsRow) {
					ui.Row().Key("other-"+r.ID).Style(s.Width(s.Fill), s.Height(singleRow), s.Padding(0, 16), s.Gap(12), s.Align(s.Center), s.Position(s.Relative)).Children(func() {
						ui.Icon(categoryIcon(r.Icon)).Style(s.FontSize(24), s.TextColor(a.swatch(r.Swatch)), s.NoShrink(true))
						ui.Text(r.Name).Style(s.Grow(1), s.FontSize(17), s.FontWeight(s.Medium), s.SingleLine(true))
						ui.Text(r.Amount).Style(s.FontSize(17), s.NoShrink(true))
						hairlineOf(lineUnlessLast(rows, func(x screen.StatsRow) string { return x.ID }, r.ID, iconLine))
					})
				})
			})
		})
	})
}

func (a *app) budgetRow(r screen.BudgetRow, line func() float32) {
	ui.Row().Key("budget-"+r.ID).Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(12), s.Position(s.Relative)).Children(func() {
		ui.Icon(categoryIcon(r.Icon)).Style(s.FontSize(24), s.TextColor(a.swatch(r.Swatch)), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(r.Name).Style(s.Grow(1), s.FontSize(17), s.FontWeight(s.Medium), s.SingleLine(true))
				ui.Text(r.Right).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			})
			a.roundedBox(ui.Row().Key("track-"+r.ID).Style(s.Width(s.Fill), s.Height(budgetBar), s.Overflow(s.Clip)).
				Role(ui.RoleProgress).Label(r.Name+"已用 "+strconv.Itoa(r.Percent)+"%"), raised, nil, capsule).Children(func() {
				a.roundedBox(ui.Row().Key("fill").Style(s.Height(budgetBar), s.Width(s.Percent(r.Used*100)),
					ui.Animate(&ui.Transition{Animation: motion("indicator").animation(), Size: true}), s.Enter(s.Width(s.Percent(0)))), func(rl roles) s.Color {
					if r.Over {
						return rl.Danger
					}
					return rl.Accent
				}, nil, capsule)
			})
			attrs := []s.Attr{s.FontSize(13)}
			switch {
			case r.Over:
				attrs = append(attrs, s.FontWeight(s.Semibold), s.TextColor(a.color(func(rl roles) s.Color { return rl.Danger })))
			case r.Near:
				attrs = append(attrs, s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			default:
				attrs = append(attrs, s.TextColor(s.Palette.TextMuted))
			}
			ui.Text(r.Note).Style(attrs...)
		})
		hairlineOf(line)
	})
}

func (a *app) budgetForm(f *screen.BudgetForm) {
	sending := func() bool { return f.Change.Get().State == screen.ChangeSending }
	ui.ScrollView().Scrollbars(false).Key("budget-form-scroll").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(8, pageX, 24)).Children(func() {
			sectionTitle("每月總預算")
			ui.Row().Style(s.Width(s.Fill)).Children(func() {
				a.amountBox(amountBox{
					key: "budget-total", label: "每月總預算", onPage: true,
					box:    func() *screen.Calculator { return f.Total },
					active: func() bool { return f.Focus.Get() == screen.BudgetTotalKey },
					bad:    func() bool { return f.Problem.Get() != "" },
					shake:  a.stats.totalShake,
					choose: func() { f.FocusOn(screen.BudgetTotalKey) },
				})
			})
			ui.Text(f.Problem.Get).Role(ui.RoleAlert).Style(s.Height(18), s.FontSize(13), s.TextColor(s.Palette.Danger))
			ui.Row().Style(s.Width(s.Fill), s.Margin(4, 0, 0), s.Align(s.Center)).Children(func() {
				ui.Text("主類別的預算").Style(s.Grow(1), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
				ui.Text(f.SumText).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			})
			a.card("budget-mains", func() {
				for i, r := range f.Rows {
					on := func() bool { return f.Focus.Get() == r.ID }
					value := func() string {
						if r.Amount.Blank() && !on() {
							return "不設定"
						}
						return screen.CurrencySymbol(r.Amount.Currency.Get()) + r.Amount.Display()
					}
					row := ui.Row().Key("main-"+r.ID).Style(s.Width(s.Fill), s.Height(formRow), s.Padding(0, 16), s.Gap(12), s.Align(s.Center), s.Position(s.Relative),
						s.Pressed(s.Opacity(0.6)))
					a.roundedBox(row, func(roles) s.Color { return s.Transparent }, func() ringKind {
						if on() {
							return ringAccent
						}
						return ringNone
					}, 0).Role(ui.RoleButton).Label(r.Name + "的預算").Checked(on).Focusable().OnClick(func() { f.FocusOn(r.ID) }).Children(func() {
						ui.Icon(categoryIcon(r.Icon)).Style(s.FontSize(24), s.TextColor(a.swatch(r.Swatch)), s.NoShrink(true))
						ui.Text(r.Name).Style(s.Grow(1), s.FontSize(17), s.FontWeight(s.Medium), s.SingleLine(true))
						ui.Text(value).Style(s.FontSize(17), s.NoShrink(true), s.TextColor(a.color(func(rl roles) s.Color {
							switch {
							case on():
								return rl.Accent
							case r.Amount.Blank():
								return rl.TextMuted
							}
							return rl.Text
						})))
						if i < len(f.Rows)-1 {
							hairline(iconLine)
						}
					})
				}
			})
			if f.Recorded {
				ui.Row().Style(s.Width(s.Fill), s.Margin(24, 0, 0)).Children(func() {
					a.pillOf("刪除預算", pillPage, true, sending, func() { a.stats.askingDelete.Set(true) })
				})
			}
		})
	})
	ui.Show(func() bool { return f.Focus.Get() != "" }, func() {
		panel := ui.Column().Key("budget-pad").Style(s.Width(s.Fill), s.Gap(8), s.Padding(bottomPad(0, 0)),
			ui.Animate(enterExit("slide-in", "pad-out", ui.Transition{Pose: true})), s.Enter(s.TranslatePercent(0, 100)), s.Exit(s.TranslatePercent(0, 100)))
		a.dragToDismiss(panel, func() { f.FocusOn("") })
		a.rounded(panel, surface, sheetRadius, sheetRadius, 0, 0).Children(func() {
			ui.Row().Key("pad-grabber").Style(s.Width(s.Fill), s.Height(20), s.Justify(s.Center), s.Align(s.Center)).
				Role(ui.RoleButton).Label("收起計算機").Focusable().OnClick(func() { f.FocusOn("") }).Children(func() {
				a.roundedBox(ui.Row().Style(s.Width(36), s.Height(5)), func(r roles) s.Color { return r.TextMuted }, nil, capsule)
			})
			a.calculator(f.Active, f.Press, func() bool { return !sending() }, f.Next, nil)
		})
	})
	ui.Show(func() bool { return f.Focus.Get() == "" }, func() {
		ui.Column().Key("budget-save").Style(s.Width(s.Fill), s.Gap(8), s.Padding(bottomPad(8, 0))).Children(func() {
			formChangeOf(f.Change)
			ui.Row().Style(s.Width(s.Fill)).Children(func() {
				a.pillOf("儲存", pillPrimary, false, sending, a.saveBudget)
			})
		})
	})
}

func (a *app) saveBudget() {
	sub, ok := a.state.BudgetSave()
	if f := a.state.BudgetState.BudgetForm.Peek(); !ok && f != nil && f.Problem.Peek() != "" {
		a.platform.Haptic(HapticError)
		refuse(a.stats.totalShake)
	}
	a.sendSaved("已儲存")(sub, ok)
}
