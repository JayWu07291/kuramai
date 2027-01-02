package main

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	statsChartHeight = 264
	statsLineHeight  = 248
	statsKindWidth   = 76
)

var statsKinds = []struct{ tab, label string }{
	{view.TabExpense, "支出"}, {view.TabIncome, "收入"}, {view.TabBalance, "結餘"},
}

var statsPeriodNames = []struct {
	period view.StatsPeriod
	label  string
}{
	{view.PeriodMonth, "月"}, {view.PeriodSixMonth, "近 6 個月"}, {view.PeriodYear, "年"}, {view.PeriodCustom, "自訂"},
}

func (a *app) watchStats() {
	ui.Watch(func() string { return a.statsFor().key() }, func(key, _ string) {
		if key != "" {
			a.reloadStats()
			return
		}
		a.state.Reads.Stats.Cancel()
		a.stats.retries.supersede()
	})
}

func statsOrder(tab string, period view.StatsPeriod) int {
	kind := slices.IndexFunc(statsKinds, func(x struct{ tab, label string }) bool { return x.tab == tab })
	place := slices.IndexFunc(statsPeriodNames, func(x struct {
		period view.StatsPeriod
		label  string
	}) bool {
		return x.period == period
	})
	return kind*len(statsPeriodNames) + place
}

func statsKey(tab string, period view.StatsPeriod) string { return tab + "/" + string(period) }

func (a *app) statsView() {
	current := func() string { return statsKey(a.state.StatsTab(), a.state.StatsPeriod()) }
	pg := newPager(ui.Untrack(current))
	scrolls := map[string]*ui.ScrollState{}
	order := map[string]int{}
	for _, k := range statsKinds {
		for _, p := range statsPeriodNames {
			key := statsKey(k.tab, p.period)
			scrolls[key] = ui.NewScrollState()
			order[key] = statsOrder(k.tab, p.period)
		}
	}
	shrinkOnScroll(func() float32 { return scrolls[pg.current.Get()].Y() }, a.shell.capsuleMini)
	ui.Watch(current, func(key, old string) {
		if old == "" || key == pg.current.Peek() {
			return
		}
		scrolls[key].ScrollTo(0, 0)
		pg.push(key, direction(order[old], order[key]))
	})
	ui.Column().Key("stats").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Row().Key("stats-bar").Style(s.Width(s.Fill), s.Height(topBarHeight), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			var segs []segment
			for _, k := range statsKinds {
				segs = append(segs, segment{key: k.tab, label: k.label,
					on:   func() bool { return a.state.StatsTab() == k.tab },
					off:  func() bool { return !a.state.StatsLive() },
					pick: func() { a.state.ChooseStatsTab(k.tab) }})
			}
			a.segmented("種類", func() float32 { return statsKindWidth }, segs)
		})
		a.statsControls()
		ui.Box().Key("stats-pages").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Position(s.Relative), s.Overflow(s.Clip)).Children(func() {
			for _, k := range statsKinds {
				for _, p := range statsPeriodNames {
					key := statsKey(k.tab, p.period)
					l := a.state.StatsAt(k.tab, p.period)
					pg.page(key, nil, func() {
						ui.ScrollView().Scrollbars(false).Key("stats-scroll").TrackScroll(scrolls[key]).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
							a.statsBody(l)
							floatClearanceSpace()
						})
					})
				}
			}
		})
	})
}

func (a *app) chooseStatsPeriod(p view.StatsPeriod) {
	if p == view.PeriodCustom {
		a.state.OpenStatsRange()
		return
	}
	a.state.ChooseStatsPeriod(p)
}

func (a *app) statsControls() {
	ui.Show(a.state.StatsLive, a.statsControlsShown)
}

func (a *app) applyStatsRange() {
	d := ui.Untrack(a.state.StatsRangeDraft)
	span := ui.Untrack(a.state.StatsRange)
	if d != nil && ui.Untrack(a.state.StatsPeriod) == view.PeriodCustom && (d.Start.Peek() != span.Start || d.End.Peek() != span.End) {
		a.stats.step = 1
	}
	a.state.ApplyStatsRangeDraft()
}

func (a *app) statsControlsShown() {
	ui.Column().Key("stats-controls").Style(s.Width(s.Fill), s.Gap(12), s.Padding(8, pageX, 0)).Children(func() {
		var segs []segment
		for _, p := range statsPeriodNames {
			segs = append(segs, segment{key: string(p.period), label: p.label,
				on:   func() bool { return a.state.StatsPeriod() == p.period },
				pick: func() { a.chooseStatsPeriod(p.period) }})
		}
		a.segmented("期間", func() float32 { return (ui.Current().Size().Get().Width - 2*pageX - 8) / 4 }, segs)
		st := a.state.StatsStepper
		ui.DynamicOn(func() bool { return st().Custom }, func(custom bool) {
			if custom {
				a.rounded(ui.Row().Key("custom-range").Style(s.Width(s.Fill), s.Height(tapTarget), s.Justify(s.Center), s.Align(s.Center), s.Gap(8),
					s.Pressed(s.Opacity(0.6))), surface, capsule).Role(ui.RoleButton).
					Label(func() string { return "自訂期間：" + st().Label + "，點一下修改" }).Focusable().OnClick(a.state.OpenStatsRange).Children(func() {
					ui.Text(func() string { return st().Label }).Style(s.FontSize(17), s.FontWeight(s.Semibold), s.SingleLine(true), s.TextColor(a.color(accent)))
					ui.Icon(downIcon).Style(s.FontSize(16), s.TextColor(a.color(accent)))
				})
				return
			}
			year := func() bool { return a.state.StatsPeriod() == view.PeriodYear }
			prev, next := func() string {
				if year() {
					return "前一年"
				}
				return "上個月"
			}, func() string {
				if year() {
					return "後一年"
				}
				return "下個月"
			}
			a.stepper("stats-stepper", func() string { return st().Label }, prev, next,
				func() bool { return !st().CanPrev }, func() bool { return !st().CanNext },
				func(d int) {
					a.stats.step = float32(d)
					a.state.StepStats(d)
				})
		})
	})
}

func daySlide(dir float32) []s.Attr {
	return []s.Attr{ui.Animate(&ui.Transition{Animation: motion("day-slide").animation(), Pose: true, Opacity: true}),
		s.Enter(s.X(dayShift*dir), s.Opacity(0))}
}

const dayShift = 32

func (a *app) stepper(key string, label, prev, next func() string, atMin, atMax func() bool, step func(int)) {
	a.rounded(ui.Row().Key(key).Style(s.Width(s.Fill), s.Height(tapTarget), s.Align(s.Center), s.NoShrink(true)), surface, capsule).Children(func() {
		a.bareIcon("prev", previousIcon, 20, nil, func() {
			if !atMin() {
				step(-1)
			}
		}).Label(prev).Disabled(atMin)
		ui.Text(label).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextAlign(s.Center), s.FontSize(17), s.FontWeight(s.Semibold), s.SingleLine(true))
		a.bareIcon("next", nextIcon, 20, nil, func() {
			if !atMax() {
				step(1)
			}
		}).Label(next).Disabled(atMax)
	})
}

func (a *app) statsBody(l screen.StatsLens) {
	ui.DynamicOn(l.Query, func(q view.StatsQuery) {
		attrs := []s.Attr{s.Width(s.Fill), s.NoShrink(true)}
		shown := ui.Untrack(func() bool { return a.state.StatsTab() == l.Tab() && a.state.StatsPeriod() == l.Period() })
		if shown && a.stats.step != 0 {
			attrs = append(attrs, daySlide(a.stats.step)...)
			a.stats.step = 0
		}
		ui.Column().Key(fmt.Sprint("stats-", q)).Style(attrs...).Children(func() {
			ui.DynamicOn(func() screen.StatsStage { return l.Summary().Stage }, func(stage screen.StatsStage) {
				switch stage {
				case screen.StatsLoading:
					a.statsSkeleton()
				case screen.StatsFailed:
					a.emptyState(emptyPage, warningIcon, "讀不到統計", ui.Untrack(l.Summary).Error,
						&emptyAction{label: "重試", icon: refreshIcon, secondary: true, busy: a.stats.retries.busy.Get, do: a.retryStats})
				case screen.StatsEmpty:
					sum := ui.Untrack(l.Summary)
					var act *emptyAction
					if sum.NoLedger {
						act = &emptyAction{label: "記一筆", do: func() { a.state.OpenEntry(a.today()) }}
					}
					a.emptyState(emptyPage, statsIcon, sum.EmptyTitle, sum.EmptyText, act)
				default:
					a.statsReady(l)
				}
			})
		})
	})
}

func (a *app) statsSkeleton() {
	ui.Column().Key("stats-skeleton").Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(8, pageX, 0), s.Gap(8)).Role(ui.RoleStatus).Label("載入中").Children(func() {
		ui.Show(func() bool { return !a.state.StatsLive() }, func() {
			a.bone("periods", 0, 40, inputRadius, surface, s.Width(s.Fill))
			a.bone("stepper", 0, tapTarget, capsule, surface, s.Width(s.Fill), s.Margin(4, 0, 0))
		})
		a.bone("label", 72, 14, capsule, surface, s.Margin(16, 0, 0))
		a.bone("total", 140, 28, capsule, surface)
		a.bone("ring", ringSize, ringSize, circle, surface, s.Margin(24, 0, 0))
	})
}

func (a *app) statsReady(l screen.StatsLens) {
	ui.DynamicOn(l.Chart, func(mode screen.ChartMode) {
		switch mode {
		case screen.ChartLine:
			a.statsSum(l)
			a.statsLine(l)
		default:
			a.statsChartArea(l, mode)
		}
	})
	a.statsBudgetRow(l)
	a.statsLegend(l)
	a.statsBalanceList(l)
	a.statsDetail(l)
	a.statsMerchants(l)
}

func (a *app) statsSum(l screen.StatsLens) {
	sum := l.Summary
	ui.Column().Key("stats-sum").Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(20, pageX, 0), s.Gap(4)).Children(func() {
		ui.Text(func() string { return sum().Label }).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.Text(func() string { return sum().Total }).Style(s.FontSize(28), s.FontWeight(s.Bold), s.SingleLine(true))
		ui.Text(func() string { return sum().Compare }).Style(s.Height(18), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	})
}

func (a *app) statsChartArea(l screen.StatsLens, mode screen.ChartMode) {
	ui.Box().Key("chart-area").Style(s.Width(s.Fill), s.Height(statsChartHeight), s.Position(s.Relative), s.NoShrink(true)).Children(func() {
		body := ui.Box().Key(fmt.Sprint("chart-", int(mode))).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
			ui.Animate(enterExit("view-fade", "view-fade", ui.Transition{Opacity: true})), s.Enter(s.Opacity(0)))
		body.Children(func() {
			if mode == screen.ChartRing {
				a.statsRing(l)
				return
			}
			a.statsBars(l)
		})
		label, icon := "改看長條圖", barsIcon
		if mode == screen.ChartBars {
			label, icon = "改看圓環圖", statsIcon
		}
		a.bareIcon(label, icon, 22, a.color(func(r roles) s.Color { return r.TextMuted }), func() {
			a.platform.Haptic(HapticSelection)
			a.state.ToggleStatsChart()
		}).Style(s.Position(s.Absolute), s.Right(8), s.Top(0))
	})
}

func (a *app) statsBudgetRow(l screen.StatsLens) {
	ui.DynamicOn(func() bool { _, ok := l.BudgetRow(); return ok }, func(shown bool) {
		if !shown {
			return
		}
		row := func() screen.StatsBudgetRow { r, _ := l.BudgetRow(); return r }
		tone := a.color(func(r roles) s.Color {
			if row().Danger {
				return r.Danger
			}
			return r.TextMuted
		})
		ui.Row().Key("budget-row-place").Style(s.Width(s.Fill), s.Padding(16, pageX, 0)).Children(func() {
			a.rounded(ui.Row().Key("budget-row").Style(s.Width(s.Fill), s.Height(listRow), s.Padding(0, 12, 0, 16), s.Gap(12), s.Align(s.Center),
				s.Pressed(s.Opacity(0.6))), surface, cardRadius).Role(ui.RoleButton).Label("預算").Focusable().OnClick(a.state.OpenBudget).Children(func() {
				ui.Icon(budgetIcon).Style(s.FontSize(24), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
					ui.Text("預算").Style(s.FontSize(17), s.FontWeight(s.Medium))
					ui.Text(func() string { return row().Detail }).Style(s.FontSize(13), s.SingleLine(true), s.TextColor(tone))
				})
				ui.Text(func() string { return row().Percent }).Style(s.FontSize(17), s.NoShrink(true), s.TextColor(tone))
				ui.Icon(nextIcon).Style(s.FontSize(18), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			})
		})
	})
}

func (a *app) statsLegend(l screen.StatsLens) {
	ui.Show(func() bool { return l.Chart() != screen.ChartLine && len(l.Legend()) > 0 }, func() {
		ui.Row().Key("legend-place").Style(s.Width(s.Fill), s.Padding(16, pageX, 0)).Children(func() {
			a.rounded(ui.Box().Key("legend").Style(s.Width(s.Fill), s.Padding(8), s.Columns(s.Repeat(2, s.Fr(1)))), surface, cardRadius).Children(func() {
				ui.For(l.Legend, func(it screen.StatsLegendItem) string { return it.ID + "/" + it.SubcategoryID }, func(it screen.StatsLegendItem) {
					a.legendItem(it)
				})
			})
		})
	})
}

func (a *app) legendItem(it screen.StatsLegendItem) {
	label := it.Name + " " + it.Percent
	el := ui.Row().Key("legend-"+cmp.Or(it.SubcategoryID, it.ID)).Style(s.Height(tapTarget), s.Padding(0, 8), s.Gap(8), s.Align(s.Center), s.MinWidth(0),
		s.Opacity(func() float32 {
			if it.Dim {
				return 0.5
			}
			return 1
		})).Role(ui.RoleButton).Label(label).Checked(func() bool { return it.Picked }).Focusable().OnClick(func() {
		if it.SubcategoryID != "" {
			a.state.OpenStatsPage(screen.StatsPage{Kind: screen.StatsPageList, CategoryID: it.ID, SubcategoryID: it.SubcategoryID})
			return
		}
		a.platform.Haptic(HapticSelection)
		a.state.PickStatsCategory(it.ID)
	})
	a.rounded(el, func(r roles) s.Color {
		if it.Picked {
			return r.Raised
		}
		return s.Transparent
	}, inputRadius).Children(func() {
		a.roundedBox(ui.Row().Style(s.Width(12), s.Height(12), s.NoShrink(true)), func(r roles) s.Color { return swatchOf(r, it.Swatch) }, nil, 4)
		ui.Text(it.Name).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(15), s.SingleLine(true))
		ui.Text(it.Percent).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
	})
}

func (a *app) statsBalanceList(l screen.StatsLens) {
	ui.Show(func() bool { return len(l.BalanceRows()) > 0 }, func() {
		ui.Column().Key("balance-list").Style(s.Width(s.Fill), s.Padding(16, pageX, 0), s.Gap(8)).Children(func() {
			ui.Text(l.BalanceTitle).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
			a.card("balance-card", func() {
				rows := l.BalanceRows
				ui.For(rows, func(r screen.StatsRow) string { return r.ID }, func(r screen.StatsRow) {
					a.statRow(statRowSpec{row: r, label: r.Name, toned: true, chevron: true, line: lineUnlessLast(rows, func(x screen.StatsRow) string { return x.ID }, r.ID, textLine),
						open: func() { a.state.OpenStatsPage(screen.StatsPage{Kind: screen.StatsPageList, Bucket: r.ID}) }})
				})
			})
		})
	})
}

func (a *app) statsDetail(l screen.StatsLens) {
	ui.Show(func() bool { return len(l.Rows()) > 0 }, func() {
		ui.Column().Key("detail").Style(s.Width(s.Fill), s.Padding(16, pageX, 0)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(tapTarget), s.Align(s.Center), s.Margin(0, -12, 0, 0)).Children(func() {
				ui.Text(func() string { return screen.StatsTabName(l.Tab()) + "明細" }).Style(s.Grow(1), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
				a.bareIcon("sort", sortIcon, 20, a.color(func(r roles) s.Color { return r.TextMuted }), func() {
					a.platform.Haptic(HapticSelection)
					a.state.ToggleStatsSort()
				}).Label(func() string {
					if a.state.StatsAscending() {
						return "排序：金額由小到大，點一下改成由大到小"
					}
					return "排序：金額由大到小，點一下改成由小到大"
				}).Style(s.ScaleY(func() float32 {
					if a.state.StatsAscending() {
						return -1
					}
					return 1
				}), ui.Animate(&ui.Transition{Animation: motion("selection").animation(), Pose: true}))
			})
			a.card("detail-card", func() {
				rows := l.Rows
				ui.For(rows, func(r screen.StatsRow) string { return r.ID }, func(r screen.StatsRow) {
					a.statRow(statRowSpec{row: r, label: r.Name + " " + r.Amount, icon: categoryIcon(r.Icon), swatch: r.Swatch,
						line: lineUnlessLast(rows, func(x screen.StatsRow) string { return x.ID }, r.ID, iconLine),
						open: func() { a.state.OpenStatsPage(screen.StatsPage{Kind: screen.StatsPageCategory, CategoryID: r.ID}) }})
				})
			})
		})
	})
}

func (a *app) statsMerchants(l screen.StatsLens) {
	top := func() []screen.StatsRow { rows, _ := l.Merchants(); return rows }
	ui.Show(func() bool { return len(top()) > 0 }, func() {
		ui.Column().Key("merchants").Style(s.Width(s.Fill), s.Padding(24, pageX, 0), s.Gap(8)).Children(func() {
			ui.Text("店家").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
			a.card("merchants-card", func() {
				ui.For(top, func(r screen.StatsRow) string { return r.ID }, func(r screen.StatsRow) {
					a.statRow(statRowSpec{row: r, label: r.Name + " " + r.Amount, icon: storeIcon, line: func() float32 { return iconLine },
						open: func() { a.state.OpenStatsPage(screen.StatsPage{Kind: screen.StatsPageList, MerchantID: r.ID}) }})
				})
				a.listRow(listItem{key: "all-merchants", title: "全部店家", height: singleRow, chevron: true,
					titleColor: a.color(accent), valueFn: func() string { _, n := l.Merchants(); return n },
					open: func() { a.state.OpenStatsPage(screen.StatsPage{Kind: screen.StatsPageMerchants}) }}).Style(s.Padding(0, 12, 0, 16))
			})
		})
	})
}

type statRowSpec struct {
	row     screen.StatsRow
	label   string
	icon    *ui.SVG
	swatch  int
	toned   bool
	chevron bool
	line    func() float32
	open    func()
}

func (a *app) statRow(sp statRowSpec) {
	r := sp.row
	el := ui.Row().Key("stat-"+r.ID).Style(s.Width(s.Fill), s.Height(listRow), s.Padding(0, 16), s.Gap(12), s.Align(s.Center), s.Position(s.Relative),
		s.Pressed(s.Opacity(0.6))).Role(ui.RoleButton).Label(sp.label).Focusable()
	if sp.open != nil {
		el.OnClick(sp.open)
	}
	el.Children(func() {
		if sp.icon != nil {
			color := a.color(func(rl roles) s.Color { return rl.TextMuted })
			if sp.swatch > 0 {
				color = a.swatch(sp.swatch)
			}
			ui.Icon(sp.icon).Style(s.FontSize(24), s.TextColor(color), s.NoShrink(true))
		}
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			ui.Text(r.Name).Style(s.FontSize(17), s.FontWeight(s.Medium), s.SingleLine(true))
			ui.Text(r.Detail).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		ui.Column().Style(s.Align(s.End), s.NoShrink(true)).Children(func() {
			amount := []s.Attr{s.FontSize(17)}
			if sp.toned {
				amount = append(amount, s.FontWeight(s.Semibold), s.TextColor(a.color(func(rl roles) s.Color {
					switch r.Tone {
					case screen.ToneIncome:
						return rl.Income
					case screen.ToneExpense:
						return rl.Expense
					}
					return rl.TextMuted
				})))
			}
			ui.Text(r.Amount).Style(amount...)
			if !sp.toned {
				ui.Text(r.Delta).Label(r.DeltaLabel).Style(s.Height(18), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			}
		})
		if sp.chevron {
			ui.Icon(nextIcon).Style(s.FontSize(18), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		}
		if sp.line != nil {
			hairlineOf(sp.line)
		}
	})
}
