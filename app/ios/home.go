package main

import (
	"fmt"
	"math"
	"strconv"

	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
)

const (
	ringSize       = 208
	ringRadius     = 92
	ringBand       = 24
	ringSegmentGap = 3
	summaryHeight  = 216
	barMaterial    = 24
	compactAfter   = 180
	monthCell      = 44
	calendarRow    = 56
	calendarDot    = 32
	singleRow      = 52
)

func (a *app) homeView(inset func() float32) {
	pg := newPager("a")
	scrolls := map[string]*ui.ScrollState{"a": ui.NewScrollState(), "b": ui.NewScrollState()}
	scrollY := func() float32 { return scrolls[pg.current.Get()].Y() }
	shrinkOnScroll(scrollY, a.shell.capsuleMini)
	barBottom := func() float32 { return inset() + topBarHeight }
	ui.Box().Key("home").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Position(s.Relative), s.Overflow(s.Clip)).Children(func() {
		a.monthPages(pg, scrolls, barBottom)
		layer := ui.NewSignal(false)
		ui.Watch(a.home.monthOpen.Get, func(open, _ bool) {
			if open {
				layer.Set(true)
				return
			}
			ui.Current().After(motion("dialog-into-control").duration, func() {
				if !a.home.monthOpen.Peek() {
					layer.Set(false)
				}
			})
		})
		ui.Box().Key("month-layer").Style(s.Position(s.Absolute), s.Left(0), s.Right(0),
			s.Top(func() s.Length { return s.Px(barBottom()) }),
			s.Height(func() s.Length {
				if layer.Get() {
					return s.Px(ui.Current().Size().Get().Height)
				}
				return s.Px(0)
			})).Children(a.monthPicker)
		a.homeBar(scrollY, inset)
	})
	a.transactionSearch()
	a.confirmDialog(a.home.askingTxDelete, "刪除這筆交易？", "", "取消", "刪除", a.keepTransaction, a.deleteTransaction)
	ui.Watch(a.home.askingTxDelete.Get, func(asking, was bool) {
		if was && !asking && a.home.deletingTx != "" {
			a.keepTransaction()
		}
	})
}

func (a *app) month() string {
	return a.state.HomeState.Month.Get()
}

func (a *app) monthPages(pg *pager, scrolls map[string]*ui.ScrollState, top func() float32) {
	ui.Watch(a.month, func(month, old string) {
		if old == "" {
			return
		}
		next := "a"
		if pg.current.Peek() == "a" {
			next = "b"
		}
		scrolls[next].ScrollTo(0, 0)
		dir := float32(1)
		if month < old {
			dir = -1
		}
		pg.push(next, dir)
	})
	for _, slot := range []string{"a", "b"} {
		pg.page(slot, nil, func() {
			shown := ""
			ui.DynamicOn(func() string {
				if pg.current.Get() == slot {
					shown = a.month()
				}
				return shown
			}, func(month string) {
				ui.ScrollView().Scrollbars(false).Key("list-"+month).TrackScroll(scrolls[slot]).Style(s.Width(s.Fill), s.Height(s.Fill),
					s.Padding(func() s.Edges { return s.Pad(top(), 0, 0, 0) })).Children(func() {
					a.homeBody(pg, slot, month)
					floatClearanceSpace()
				})
			})
		})
	}
}

type viewSwap int

const (
	viewStill viewSwap = iota
	viewToCalendar
	viewToList
)

type homeStage int

const (
	stageLoading homeStage = iota
	stageFailed
	stageReady
)

func (a *app) homeBody(pg *pager, slot, month string) {
	var home screen.Home
	var ring screen.Ring
	homeNow := func() screen.Home {
		if pg.current.Get() == slot {
			home = a.state.HomeState.Home.Get()
		}
		return home
	}
	ringNow := func() screen.Ring {
		if pg.current.Get() == slot {
			ring = a.state.Ring()
		}
		return ring
	}
	ui.DynamicOn(func() homeStage {
		switch h := homeNow(); {
		case h.Error != "":
			return stageFailed
		case !h.Ready:
			return stageLoading
		}
		return stageReady
	}, func(stage homeStage) {
		switch stage {
		case stageFailed:
			ui.DynamicOn(func() string { return homeNow().Error }, func(msg string) {
				a.emptyState(emptyPage, warningIcon, "讀不到這個月的帳", msg, &emptyAction{label: "重試", icon: refreshIcon, secondary: true, busy: a.shell.retrying.Get, do: a.retry})
			})
		case stageLoading:
			a.homeSkeleton()
		default:
			ui.Show(func() bool {
				return a.state.EntryState.PreferencesError.Get() != ""
			}, func() {
				ui.Text(func() string {
					return "設定沒有存下來：" + a.state.EntryState.PreferencesError.Get()
				}).Style(s.TextColor(s.Palette.Danger), s.Padding(0, pageX, 8))
			})
			a.monthSummary(homeNow, ringNow)
			ui.Column().Style(s.Width(s.Fill), s.Height(24), s.NoShrink(true))
			open := false
			ui.DynamicOn(func() bool {
				if pg.current.Get() == slot {
					open = a.state.HomeState.CalendarOpen.Get()
				}
				return open
			}, func(calendar bool) {
				if calendar {
					a.homeCalendar(pg, slot, month, homeNow)
					return
				}
				a.homeList(month, homeNow)
			})
		}
	})
}

func (a *app) homeList(month string, home func() screen.Home) {
	var first, rest []s.Attr
	if a.home.viewAnim == viewToList {
		fade := []s.Attr{ui.Animate(&ui.Transition{Animation: motion("view-fade").animation(), Opacity: true}), s.Enter(s.Opacity(0))}
		first, rest = fade, fade
		if leadsWith(ui.Untrack(home), ui.Untrack(a.state.MonthCalendar).Picked) {
			first = []s.Attr{ui.Animate(&ui.Transition{Animation: motion("view-unroll").animation(), Pose: true}), s.Enter(s.Y(calendarHeight(month)))}
			rest = []s.Attr{ui.Animate(&ui.Transition{Animation: motion("view-rest-in").animation(), Opacity: true}), s.Enter(s.Opacity(0))}
		}
	}
	ui.Show(func() bool { return len(home().Days) == 0 }, func() {
		ui.DynamicOn(a.state.HasPaymentAccounts, func(has bool) {
			if has {
				a.noTransactions(month)
				return
			}
			a.emptyState(emptyPage, walletIcon, "帳本還是空的", "先新增付款帳戶，就能記第 1 筆。", &emptyAction{label: "新增付款帳戶", do: func() {
				a.openTab(screen.TabAccounts)
				a.openAccountForm("")
			}})
		})
	})
	ui.Column().Key("first-day").Style(append([]s.Attr{s.Width(s.Fill)}, first...)...).Children(func() {
		a.cardList("first", "home", func() []cardItem { return dayItems(firstDay(home().Days), "") })
	})
	ui.Column().Key("other-days").Style(append([]s.Attr{s.Width(s.Fill)}, rest...)...).Children(func() {
		a.cardList("rest", "home", func() []cardItem { return gapped(dayItems(otherDays(home().Days), "")) })
	})
}

func leadsWith(h screen.Home, date string) bool { return len(h.Days) > 0 && h.Days[0].Date == date }

func firstDay(days []screen.HomeDay) []screen.HomeDay { return days[:min(len(days), 1)] }

func otherDays(days []screen.HomeDay) []screen.HomeDay { return days[min(len(days), 1):] }

func gapped(items []cardItem) []cardItem {
	if len(items) > 0 {
		items[0].Gap = true
	}
	return items
}

func (a *app) noTransactions(month string) {
	if month != ui.Untrack(a.state.ThisMonth) {
		a.emptyState(emptyPage, listIcon, screen.MonthLabel(month)+"沒有交易", "", nil)
		return
	}
	a.emptyState(emptyPage, listIcon, "這個月還沒有交易", "記下第 1 筆後，會照日期排在這裡。", &emptyAction{label: "記一筆", secondary: true, do: func() {
		a.state.OpenEntry(a.today())
	}})
}

var barFade = ui.Animation{Duration: ms(120), Ease: ui.CubicBezier(0, 0, 1, 1), NonMotion: true}

func (a *app) homeBar(scrollY func() float32, inset func() float32) {
	material := func() float32 {
		if a.home.monthOpen.Get() {
			return 1
		}
		return min(1, max(0, scrollY())/barMaterial)
	}
	shown := ui.AnimateTo(material, barFade)
	compact := func() bool {
		return scrollY() > compactAfter && a.state.HomeState.Home.Get().Ready
	}
	ui.Box().Key("home-bar").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0),
		s.Height(func() s.Length { return s.Px(inset() + topBarHeight) })).Children(func() {
		a.barMaterial(shown)
		ui.Row().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(topBarHeight), s.Align(s.Center), s.Padding(0, 4, 0, pageX)).Children(func() {
			ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() { a.streakChip(material) })
			a.monthTitle(compact)
			ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Justify(s.End)).Children(func() {
				ui.DynamicOn(a.state.HomeState.CalendarOpen.Get, func(open bool) {
					label, icon := "切換到月曆", calendarIcon
					if open {
						label, icon = "切換到列表", listIcon
					}
					a.bareIcon(label, icon, 24, nil, func() {
						a.closeMonths()
						a.shell.openSwipe.Set("")
						a.home.viewAnim, a.home.dayDir = viewToList, 0
						a.home.flyGen++
						if !a.state.HomeState.CalendarOpen.Peek() {
							a.home.viewAnim = viewToCalendar
						}
						a.state.ToggleCalendar()
						ui.Current().After(motion("view-unroll").duration+motion("view-fade").duration, func() { a.home.viewAnim = viewStill })
					})
				})
				a.bareIcon("搜尋", searchIcon, 24, nil, a.openSearch)
			})
		})
	})
}

func (a *app) barMaterial(shown *ui.Animated) {
	ui.Box().Key("bar-material").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), ui.LiveOpacity(shown)).
		Material(glass.Blur{Radius: materialBlur}).Children(func() {
		ui.Row().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Background(a.color(materialTint)))
		ui.Row().Key("bar-line").Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(1), s.Background(s.Palette.Border))
	})
}

func (a *app) streakChip(material func() float32) {
	chip := a.state.StreakChip
	color := a.color(func(r roles) s.Color {
		if chip().Today {
			return r.Accent
		}
		return r.TextMuted
	})
	el := ui.Row().Key("streak").Style(s.Height(chipHeight), s.Padding(0, 12, 0, 8), s.Gap(4), s.Align(s.Center)).
		Role(ui.RoleImage).Label(func() string { return chip().Label })
	a.roundedBox(el, func(r roles) s.Color {
		if material() >= 0.5 {
			return r.Raised
		}
		return r.Surface
	}, nil, capsule).Children(func() {
		ui.Icon(streakIcon).Style(s.FontSize(18), s.TextColor(color))
		var last screen.StreakChip
		ui.DynamicOn(func() screen.StreakChip {
			c := chip()
			c.Label, c.Today = "", false
			return c
		}, func(c screen.StreakChip) {
			grew := c.Known && last.Known && c.Days > last.Days
			last = c
			attrs := []s.Attr{s.FontSize(15), s.FontWeight(s.Semibold), s.MinWidth(10), s.TextAlign(s.Center), s.TextColor(color)}
			if grew {
				a.platform.Haptic(HapticSuccess)
				attrs = append(attrs, ui.Animate(&ui.Transition{Animation: motion("confirm").animation(), Opacity: true, Pose: true}), s.Enter(s.Scale(0.6), s.Opacity(0.4)))
			}
			ui.Text(c.Count).Key("count-" + c.Count).Style(attrs...)
		})
	})
}

func (a *app) monthTitle(compact func() bool) {
	ui.Column().Key("month-title").Style(s.Height(48), s.Padding(0, 8), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true), s.Pressed(s.Opacity(0.6))).
		Role(ui.RoleButton).Label(func() string { return screen.MonthLabel(a.month()) + "，選擇月份" }).Focusable().OnClick(func() {
		if a.home.monthOpen.Peek() {
			a.closeMonths()
			return
		}
		a.home.pickYear.Set(yearOf(a.state.HomeState.Month.Peek()))
		a.home.monthOpen.Set(true)
	}).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
			ui.Text(func() string { return screen.MonthLabel(a.month()) }).Style(s.FontSize(17), s.FontWeight(s.Semibold), s.SingleLine(true))
			ui.Icon(downIcon).Style(s.FontSize(14), s.Rotate(func() float32 {
				if a.home.monthOpen.Get() {
					return 180
				}
				return 0
			}), ui.Animate(&ui.Transition{Animation: motion("selection").animation(), Pose: true}))
		})
		ui.Box().Key("summary-room").Style(s.Overflow(s.Clip),
			s.Height(func() s.Length {
				if compact() {
					return s.Px(15)
				}
				return s.Px(0)
			}),
			ui.Animate(&ui.Transition{Animation: motion("compact-summary").animation(), Height: true})).Children(func() {
			ui.Show(compact, func() {
				ui.Text(func() string {
					return a.state.HomeState.Home.Get().Summary()
				}).Key("summary").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true),
					ui.Animate(&ui.Transition{Animation: motion("compact-summary").animation(), Opacity: true}), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)))
			})
		})
	})
}

func (a *app) monthPicker() {
	c := ui.Current()
	ui.Show(a.home.monthOpen.Get, func() {
		ui.Row().Key("month-scrim").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0),
			s.Height(func() s.Length { return s.Px(c.Size().Get().Height) }), s.Background(s.RGBA(0, 0, 0, 0.4)),
			ui.Animate(enterExit("grow-from-control", "dialog-into-control", ui.Transition{Opacity: true})), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0))).
			OnClick(a.closeMonths)
		panel := ui.Column().Key("month-panel").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Padding(4, pageX, 16), s.Gap(12),
			ui.Animate(enterExit("grow-from-control", "dialog-into-control", ui.Transition{Opacity: true, Pose: true})),
			s.Origin(0.5, 0), s.Enter(s.Opacity(0), s.Scale(0.16)), s.Exit(s.Opacity(0), s.Scale(0.16))).Role(ui.RoleDialog).Label("選擇月份")
		a.rounded(panel, raised, 0, 0, dialogRadius, dialogRadius).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(tapTarget), s.Align(s.Center)).Children(func() {
				a.bareIcon("前一年", previousIcon, 20, nil, func() { a.home.pickYear.Update(func(y int) int { return y - 1 }) }).Style(s.Margin(0, 0, 0, -12))
				ui.Textf("%d 年", a.home.pickYear).Style(s.FontSize(17), s.FontWeight(s.Semibold))
				a.bareIcon("後一年", nextIcon, 20, nil, func() { a.home.pickYear.Update(func(y int) int { return y + 1 }) }).
					Disabled(func() bool { return a.home.pickYear.Get() >= yearOf(a.state.ThisMonth()) })
				ui.Spacer()
				a.chip("this-month", "本月", func() bool { return false }, false, func() { a.pickMonth(ui.Untrack(a.state.ThisMonth), true) })
			})
			a.monthCells(c)
		})
	})
}

func yearOf(month string) int {
	y, _ := strconv.Atoi(month[:4])
	return y
}

func (a *app) monthCells(c *ui.Context) {
	cellWidth := func() float32 { return (c.Size().Get().Width - 2*pageX - 3*8) / 4 }
	picked := ui.NewMemo(func() int {
		m := a.month()
		if t := a.home.monthTarget.Get(); t != "" {
			m = t
		}
		if yearOf(m) != a.home.pickYear.Get() {
			return -1
		}
		n, _ := strconv.Atoi(m[5:])
		return n - 1
	})
	sel := ui.NewSelector(picked)
	ui.Box().Key("months").Style(s.Width(s.Fill), s.Position(s.Relative), s.Columns(s.Repeat(4, s.Fr(1))), s.AutoRows(s.Tracks(s.Fixed(monthCell))), s.Gap(8)).Children(func() {
		ui.Row().Key("month-indicator").Style(s.Position(s.Absolute), s.Height(monthCell),
			s.Width(func() s.Length { return s.Px(cellWidth()) }),
			s.Left(func() s.Length { return s.Px(float32(max(picked.Get(), 0)%4) * (cellWidth() + 8)) }),
			s.Top(func() s.Length { return s.Px(float32(max(picked.Get(), 0)/4) * (monthCell + 8)) }),
			s.Opacity(func() float32 {
				if picked.Get() < 0 {
					return 0
				}
				return 1
			}),
			ui.Animate(&ui.Transition{Animation: motion("indicator").animation(), Position: true, Opacity: true})).Children(func() {
			a.stretched(picked.Get, accent, capsule)
		})
		for i := range 12 {
			on := func() bool { return sel.Is(i) }
			month := func() string { return fmt.Sprintf("%04d-%02d", a.home.pickYear.Get(), i+1) }
			off := func() bool { return !a.state.CanShowMonth(month()) }
			ui.Row().Key(fmt.Sprint("month-", i+1)).Style(s.Height(monthCell), s.Justify(s.Center), s.Align(s.Center), s.Disabled(s.Opacity(0.4))).
				Role(ui.RoleButton).Label(fmt.Sprintf("%d 月", i+1)).Checked(on).Disabled(off).Focusable().OnClick(func() {
				if ui.Untrack(off) || a.home.cancelPick != nil {
					return
				}
				a.platform.Haptic(HapticSelection)
				a.pickMonth(ui.Untrack(month), false)
			}).Children(func() {
				ui.Text(fmt.Sprintf("%d 月", i+1)).Style(s.FontSize(17), s.TextColor(a.color(func(r roles) s.Color {
					if on() {
						return r.AccentText
					}
					return r.Text
				})), s.Dynamic(func() s.Attr {
					if on() {
						return s.FontWeight(s.Semibold)
					}
					return s.Attr{}
				}), ui.Animate(&ui.Transition{Animation: motion("selection").animation(), Colors: true}))
			})
		}
	})
}

func (a *app) closeMonths() {
	if a.home.cancelPick != nil {
		a.home.cancelPick()
		a.home.cancelPick = nil
	}
	a.home.monthTarget.Set("")
	a.home.monthOpen.Set(false)
}

func (a *app) pickMonth(month string, today bool) {
	if a.home.cancelPick != nil {
		a.home.cancelPick()
		a.home.cancelPick = nil
	}
	if month == a.state.HomeState.Month.Peek() {
		a.home.monthTarget.Set("")
		a.home.monthOpen.Set(false)
		if today {
			a.state.PickDay("")
		}
		return
	}
	a.home.monthTarget.Set(month)
	a.showMonth(month)
	a.home.cancelPick = ui.Current().After(motion("indicator").duration, func() {
		a.home.cancelPick = nil
		a.home.monthOpen.Set(false)
		a.home.monthTarget.Set("")
	})
}

func (a *app) monthSummary(home func() screen.Home, ring func() screen.Ring) {
	text := func(pick func(screen.Home) screen.Money) func() string {
		return func() string {
			h := home()
			if !h.Ready {
				return screen.Unknown
			}
			return pick(h).Text
		}
	}
	total := func(key, label string, amount func() string, tone func(roles) s.Color, end bool) {
		side := []s.Attr{s.Position(s.Absolute), s.Top(0)}
		if end {
			side = append(side, s.Right(0), s.Align(s.End))
		} else {
			side = append(side, s.Left(0))
		}
		ui.Column().Key(key).Style(side...).Children(func() {
			ui.Text(label).Style(s.FontSize(17), s.TextColor(a.color(tone)))
			ui.Text(amount).Style(s.FontSize(17), s.FontWeight(s.Semibold), s.SingleLine(true))
		})
	}
	ui.Column().Key("summary").Style(s.Width(s.Fill), s.Padding(4, pageX, 0), s.NoShrink(true)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(summaryHeight), s.Position(s.Relative)).Children(func() {
			total("expense", "月支出", text(func(h screen.Home) screen.Money { return h.Expense }), func(r roles) s.Color { return r.Expense }, false)
			total("income", "月收入", text(func(h screen.Home) screen.Money { return h.Income }), func(r roles) s.Color { return r.Income }, true)
			a.ring(ring)
		})
	})
}

func (a *app) ring(ring func() screen.Ring) {
	c := ui.Current()
	label := func() string {
		r := ring()
		other := "預算"
		if r.Mode == screen.RingBudget {
			other = "結餘"
		}
		return r.Label + " " + r.Big + "，點一下切換到" + other
	}
	switching := motion("indicator").animation()
	income := ui.AnimateTo(func() float32 { return ring().IncomeShare }, switching)
	budget := ui.AnimateTo(func() float32 {
		if ring().Mode == screen.RingBudget {
			return 1
		}
		return 0
	}, switching)
	length := ui.AnimateTo(func() float32 {
		if r := ring(); r.Mode == screen.RingBudget {
			return r.Used
		} else {
			return r.ExpenseShare
		}
	}, switching)
	el := ui.Column().Key("ring").Style(s.Position(s.Absolute), s.Top(8), s.Width(ringSize), s.Height(ringSize),
		s.Left(func() s.Length { return s.Px((c.Size().Get().Width - 2*pageX - ringSize) / 2) }),
		s.Justify(s.Center), s.Align(s.Center), s.Pressed(s.Opacity(0.8))).
		Role(ui.RoleButton).Label(label).Focusable().OnClick(func() {
		a.platform.Haptic(HapticSelection)
		a.state.ToggleRing()
	})
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		now := ui.Untrack(ring)
		a.paintRing(p, r, ringPaint{income: income.Peek(), length: length.Peek(), budget: budget.Peek(), over: now.Over, empty: now.IncomeShare == 0 && now.ExpenseShare == 0})
	})
	ui.Effect(func() {
		income.Get()
		length.Get()
		budget.Get()
		ring()
		a.shell.look.Get()
		el.Repaint()
	})
	el.Children(func() {
		ui.Text(func() string { return ring().Label }).Style(s.Height(18), s.FontSize(13), nearLabel(func() bool { return ring().Near }))
		ui.Text(func() string { return ring().Big }).Style(s.Margin(4, 0, 0), s.SingleLine(true), s.Dynamic(func() s.Attr {
			if ring().Muted {
				return s.Of(s.FontSize(17), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
			}
			return s.Of(s.FontSize(28), s.FontWeight(s.Bold))
		}), s.TextColor(a.color(func(rl roles) s.Color {
			switch r := ring(); {
			case r.Danger:
				return rl.Danger
			case r.Muted:
				return rl.TextMuted
			}
			return rl.Text
		})))
		ui.Text(func() string { return ring().Small }).Style(s.Height(18), s.Margin(4, 0, 0), s.FontSize(13), s.TextColor(a.color(func(rl roles) s.Color {
			if ring().Danger {
				return rl.Danger
			}
			return rl.TextMuted
		})))
		ui.Row().Key("ring-dots").Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(44), s.Justify(s.Center), s.Gap(6)).Children(func() {
			for _, mode := range []screen.RingMode{screen.RingBalance, screen.RingBudget} {
				a.roundedBox(ui.Row().Style(s.Width(6), s.Height(6)), func(r roles) s.Color {
					if ring().Mode == mode {
						return r.Text
					}
					return r.Border
				}, nil, circle)
			}
		})
	})
}

func nearLabel(near func() bool) s.Attr {
	return s.Dynamic(func() s.Attr {
		if near() {
			return s.Of(s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
		}
		return s.TextColor(s.Palette.TextMuted)
	})
}

type ringPaint struct {
	income, length, budget float32
	over, empty            bool
}

var ringPad = ringSegmentGap / math.Hypot(ringRadius-ringBand/2, ringRadius+ringBand/2)

func (a *app) paintRing(p *ui.Painter, box ui.Rect, r ringPaint) {
	rl := ui.Untrack(a.shell.look.Get).of(p.Theme().Dark)
	cx, cy := box.X+box.W/2, box.Y+box.H/2
	inner, outer := float32(ringRadius-ringBand/2), float32(ringRadius+ringBand/2)
	turn := 2 * math.Pi
	sector := func(from, to, pad float64, color s.Color) {
		if to-from < 0.001 {
			return
		}
		if to-from > 0.999 {
			from, to, pad = 0, 1, 0
		}
		p.FillPath(chart.Sector(cx, cy, inner, outer, chart.Slice{Start: from * turn, End: to * turn, Pad: pad}), color)
	}
	sector(0, 1, 0, rl.Surface)
	balance := float64(1 - r.budget)
	income := float64(min(max(r.income, 0), 1))
	length := float64(min(max(r.length, 0), 1))
	if !r.empty && balance > 0 {
		sector(0, income, ringPad, rl.Income.Alpha(float32(balance)))
	}
	target := rl.Accent
	if r.over {
		target = rl.Danger
	}
	color := rl.Expense.Mix(target, r.budget)
	if r.empty {
		color = target.Alpha(r.budget)
	}
	pad := ringPad * balance
	if income < 0.001 {
		pad = 0
	}
	sector(1-length, 1, pad, color)
}

func (a *app) homeCalendar(pg *pager, slot, month string, home func() screen.Home) {
	c := ui.Current()
	var days [6][7]screen.CalendarDay
	daysNow := func() [6][7]screen.CalendarDay {
		if pg.current.Get() == slot {
			days = a.state.MonthCalendarDays()
		}
		return days
	}
	var picked string
	pickedNow := func() string {
		if pg.current.Get() == slot {
			picked = a.state.PickedCalendarDay()
		}
		return picked
	}
	var cal screen.Calendar
	calNow := func() screen.Calendar {
		if pg.current.Get() == slot {
			cal = a.state.MonthCalendar()
		}
		return cal
	}
	dayInfo := func(date string) screen.CalendarDay {
		for _, w := range daysNow() {
			for _, d := range w {
				if d.Date == date {
					return d
				}
			}
		}
		return screen.CalendarDay{}
	}
	rolled := s.ClipInset(s.Inset{Bottom: 100, Percent: true})
	unroll := motion("view-unroll")
	shares := func(date string) bool { return leadsWith(ui.Untrack(home), date) }
	toCalendar := a.home.viewAnim == viewToCalendar
	fade := motion("view-fade")
	grid := []s.Attr{s.Width(s.Fill), s.Padding(0, pageX, 16), s.Dynamic(func() s.Attr {
		if shares(pickedNow()) {
			return s.Of(ui.Animate(&ui.Transition{Animation: unroll.animation(), ClipInset: true, Opacity: true}), s.Exit(rolled))
		}
		return s.Of(ui.Animate(&ui.Transition{Animation: fade.animation(), ClipInset: true, Opacity: true}), s.Exit(s.Opacity(0)))
	})}
	switch {
	case toCalendar && shares(ui.Untrack(pickedNow)):
		grid = append(grid, s.Enter(rolled))
	case toCalendar:
		grid = append(grid, s.Enter(s.Opacity(0)))
	}
	ui.Column().Key("calendar").Style(grid...).Children(func() {
		a.monthGrid(month, pickedNow, a.state.Today, func(date string) {
			a.platform.Haptic(HapticSelection)
			a.home.dayDir = direction(dayIndex(ui.Untrack(pickedNow)), dayIndex(date))
			a.home.flyGen++
			a.state.PickDay(date)
		}, dayCell{
			row: calendarRow, size: calendarDot,
			width: func() float32 { return c.Size().Get().Width - 2*pageX },
			note:  func(date string) screen.Money { return dayInfo(date).Net },
			off:   func(date string) bool { return dayInfo(date).Future },
		})
	})
	ui.DynamicOn(pickedNow, func(date string) {
		leave := ui.Transition{Opacity: true, Pose: true, ExitDuration: -1}
		if !shares(date) {
			leave.ExitDuration, leave.ExitEase = motion("view-fade").duration, motion("view-fade").ease()
		}
		attrs := []s.Attr{s.Width(s.Fill), s.Exit(s.Opacity(0))}
		switch {
		case a.home.dayDir != 0:
			leave.Animation = motion("day-slide").animation()
			attrs = append(attrs, s.Enter(s.X(32*a.home.dayDir), s.Opacity(0)))
		case toCalendar && shares(date):
			leave.Animation = unroll.animation()
			attrs = append(attrs, s.Enter(s.Y(-calendarHeight(month))))
		case toCalendar:
			leave.Animation = motion("view-fade").animation()
			attrs = append(attrs, s.Enter(s.Opacity(0)))
		default:
			leave.Animation = motion("view-fade").animation()
		}
		attrs = append(attrs, ui.Animate(&leave))
		ui.Column().Key("picked-" + date).Style(attrs...).Children(func() {
			a.cardList("picked-day", "day", func() []cardItem { return dayItems([]screen.HomeDay{calNow().Day}, "這天沒有交易") })
		})
	})
}

func dayIndex(date string) int {
	if len(date) < 10 {
		return 0
	}
	n, _ := strconv.Atoi(date[8:10])
	return n
}

func (a *app) openSearch() {
	a.closeMonths()
	a.shell.openSwipe.Set("")
	a.shell.capsuleMini.Set(false)
	a.state.OpenSearch()
}

func (a *app) closeSearch() {
	a.home.searchOrder.nextReload()
	a.shell.openSwipe.Set("")
	a.state.CloseSearch()
}

func (a *app) transactionSearch() {
	safe := ui.Current().SafeArea()
	ui.Show(a.state.HomeState.SearchOpen.Get, func() {
		searchText := ui.NewSignal(a.state.HomeState.SearchQuery.Peek())
		ui.Watch(searchText.Get, func(text, _ string) { a.search(text) })
		ui.Overlay(func() {
			ui.Column().Key("search-page").Style(
				s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
				s.Background(s.Palette.Background),
				s.Padding(func() s.Edges { return s.Pad(safe.Get().Top, 0, 0, 0) }),
				ui.Animate(enterExit("view-fade", "page-content-out", ui.Transition{Opacity: true})),
				s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)),
			).Role(ui.RoleDialog).Label("搜尋").Modal().OverlayShortcut(0, ui.KeyEscape, a.closeSearch).Children(func() {
				ui.Row().Key("search-bar").Style(s.Width(s.Fill), s.Height(56), s.Align(s.Center), s.Gap(4), s.Padding(0, pageX, 0, 4), s.NoShrink(true)).Children(func() {
					a.bareIcon("返回", previousIcon, 24, nil, a.closeSearch)
					a.searchBox(searchText)
				})
				ui.ScrollView().Scrollbars(false).Key("search-results").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
					a.searchResults(searchText)
					ui.Column().Style(s.Width(s.Fill), s.Height(func() s.Length { return s.Px(max(safe.Get().Bottom, 16)) }), s.NoShrink(true))
				})
			})
		})
	})
}

func (a *app) searchBox(searchText *ui.Signal[string]) {
	focused := ui.NewSignal(false)
	grow := motion("grow-from-control")
	scale := ui.NewAnimated(float32(0.12), grow.animation())
	fade := ui.NewAnimated(float32(0), ui.Animation{Duration: grow.duration, Ease: grow.ease(), NonMotion: true})
	scale.Set(1)
	fade.Set(1)
	box := ui.Row().Key("search-field").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(48), s.Padding(0, 0, 0, 12), s.Gap(8), s.Align(s.Center),
		s.Origin(1, 0.5), ui.LivePose(ui.AnimatedPose{Scale: scale}), ui.LiveOpacity(fade))
	a.roundedBox(box, surface, func() ringKind {
		if focused.Get() {
			return ringAccent
		}
		return ringNone
	}, inputRadius).Children(func() {
		ui.Icon(searchIcon).Style(s.FontSize(18), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.TextInputBase(searchText).Placeholder("品項、店家、備註、標籤").ReturnKey(ui.ReturnSearch).AutoFocus().OnFocus(func(on bool) { focused.Set(on) }).Label("搜尋交易").
			Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(48), s.FontSize(17), s.Background(s.Transparent))
		ui.Show(func() bool { return searchText.Get() != "" }, func() {
			a.bareIcon("清除", closeIcon, 18, a.color(func(r roles) s.Color { return r.TextMuted }), func() { searchText.Set("") })
		})
	})
}

type searchStage int

const (
	searchIdle searchStage = iota
	searchWaiting
	searchFailed
	searchNone
	searchFound
)

func (a *app) searchStage() searchStage {
	r := a.state.HomeState.Search.Get()
	switch {
	case a.state.HomeState.SearchQuery.Get() == "":
		return searchIdle
	case !r.Ready:
		return searchWaiting
	case r.Error != "":
		return searchFailed
	case len(r.Groups) == 0:
		return searchNone
	}
	return searchFound
}

func (a *app) searchResults(searchText *ui.Signal[string]) {
	ui.DynamicOn(a.searchStage, func(stage searchStage) {
		switch stage {
		case searchIdle:
			ui.Text("搜尋全部期間的交易").Style(s.Width(s.Fill), s.Padding(24, pageX), s.TextAlign(s.Center), s.FontSize(15), s.TextColor(s.Palette.TextMuted))
		case searchFailed:
			ui.DynamicOn(func() string { return a.state.HomeState.Search.Get().Error }, func(msg string) {
				a.emptyState(emptyPage, warningIcon, "搜尋不了", msg, &emptyAction{label: "重試", icon: refreshIcon, secondary: true, do: func() {
					a.state.SearchFor("")
					a.search(searchText.Peek())
				}})
			})
		case searchNone:
			ui.DynamicOn(a.state.HomeState.SearchQuery.Get, func(q string) {
				a.emptyState(emptyPage, searchIcon, "沒有符合「"+q+"」的交易", "試試店家、標籤或備註裡的字。", &emptyAction{label: "清除搜尋", secondary: true, do: func() { searchText.Set("") }})
			})
		case searchFound:
			ui.Row().Key("found").Style(s.Width(s.Fill), s.Padding(8, pageX, 16)).Children(func() {
				ui.Text(func() string { return a.state.HomeState.Search.Get().Count }).Style(s.Grow(1), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				ui.Text(func() string { return a.state.HomeState.Search.Get().Total }).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			})
			a.cardList("found-list", "search", func() []cardItem { return searchItems(a.state.HomeState.Search.Get().Groups) })
		}
	})
}

func shrinkOnScroll(scrollY func() float32, shrunk *ui.Signal[bool]) {
	lastY := float32(0)
	ui.Watch(scrollY, func(y, _ float32) {
		if abs32(y-lastY) < 12 {
			return
		}
		shrink := y > lastY && y > barMaterial
		lastY = y
		if shrunk.Peek() != shrink {
			shrunk.Set(shrink)
		}
	})
}
