package main

import (
	"fmt"
	"math"
	"strconv"

	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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

func (a *app) homeView() {
	pg := newPager("a")
	scrolls := map[string]*ui.ScrollState{"a": ui.NewScrollState(), "b": ui.NewScrollState()}
	scrollY := func() float32 { return scrolls[pg.current.Get()].Y() }
	ui.Column().Key("home").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		a.homeBar(scrollY)
		ui.Box().Key("home-body").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Position(s.Relative), s.Overflow(s.Clip)).Children(func() {
			a.monthPages(pg, scrolls)
			a.monthPicker()
		})
	})
	a.transactionSearch()
	a.confirmDialog(a.askingTxDelete, "刪除這筆交易？", "", "取消", "刪除", func() { a.askingTxDelete.Set(false) }, a.deleteTransaction)
}

func (a *app) month() string {
	a.rev.Get()
	return a.state.Month
}

func (a *app) monthPages(pg *pager, scrolls map[string]*ui.ScrollState) {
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
				ui.ScrollView().Key("list-"+month).TrackScroll(scrolls[slot]).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					a.homeBody(pg, slot)
					floatClearanceSpace()
				})
			})
		})
	}
}

type homeShape struct{ failed, calendar bool }

func (a *app) homeBody(pg *pager, slot string) {
	var shape homeShape
	var home screen.Home
	var ring screen.Ring
	current := func() bool {
		if pg.current.Get() != slot {
			return false
		}
		a.rev.Get()
		return true
	}
	homeNow := func() screen.Home {
		if current() {
			home = a.state.Home
		}
		return home
	}
	ringNow := func() screen.Ring {
		if current() {
			ring = a.state.Ring()
		}
		return ring
	}
	ui.DynamicOn(func() homeShape {
		if current() {
			shape = homeShape{failed: a.state.Home.Error != "", calendar: a.state.CalendarOpen}
		}
		return shape
	}, func(sh homeShape) {
		if sh.failed {
			pg.whileCurrent(slot, a.rev.Get, func() {
				a.emptyState(emptyPage, warningIcon, "讀不到這個月的帳", a.state.Home.Error, &emptyAction{label: "重試", icon: refreshIcon, secondary: true, do: a.reread})
			})
			return
		}
		pg.whileCurrent(slot, a.rev.Get, func() {
			if a.state.PreferencesError != "" {
				ui.Text("設定沒有存下來："+a.state.PreferencesError).Style(s.TextColor(s.Palette.Danger), s.Padding(0, pageX, 8))
			}
		})
		a.monthSummary(homeNow, ringNow)
		ui.Column().Style(s.Width(s.Fill), s.Height(24), s.NoShrink(true))
		if sh.calendar {
			a.homeCalendar(pg, slot)
			return
		}
		pg.whileCurrent(slot, a.rev.Get, func() {
			h := a.state.Home
			if h.Ready && len(h.Days) == 0 {
				a.noTransactions()
			}
			ui.Column().Key("days").Style(s.Width(s.Fill), s.Gap(16), s.Padding(0, pageX)).Children(func() {
				for _, d := range h.Days {
					a.dayCard(d, "")
				}
			})
		})
	})
}

func (a *app) noTransactions() {
	month := a.state.Month
	if month != a.state.ThisMonth() {
		a.emptyState(emptyPage, listIcon, screen.MonthLabel(month)+"沒有交易", "", nil)
		return
	}
	a.emptyState(emptyPage, listIcon, "這個月還沒有交易", "記下第 1 筆後，會照日期排在這裡。", &emptyAction{label: "記一筆", secondary: true, do: func() {
		a.state.OpenEntry(a.today())
		a.bump()
	}})
}

func (a *app) homeBar(scrollY func() float32) {
	material := func() float32 {
		if a.monthOpen.Get() {
			return 1
		}
		return min(1, max(0, scrollY())/barMaterial)
	}
	compact := func() bool {
		a.rev.Get()
		return scrollY() > compactAfter && a.state.Home.Ready
	}
	ui.Box().Key("home-bar").Style(s.Width(s.Fill), s.Height(topBarHeight), s.Position(s.Relative), s.NoShrink(true)).Children(func() {
		ui.Row().Key("bar-material").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
			s.Background(a.color(surface)), s.Opacity(material))
		ui.Row().Key("bar-line").Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(1),
			s.Background(s.Palette.Border), s.Opacity(material))
		ui.Row().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Align(s.Center), s.Padding(0, 4, 0, pageX)).Children(func() {
			ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() { a.streakChip(material) })
			a.monthTitle(compact)
			ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Justify(s.End)).Children(func() {
				ui.DynamicOn(func() bool {
					a.rev.Get()
					return a.state.CalendarOpen
				}, func(open bool) {
					label, icon := "切換到月曆", calendarIcon
					if open {
						label, icon = "切換到列表", listIcon
					}
					a.bareIcon(label, icon, 24, nil, func() {
						a.monthOpen.Set(false)
						a.state.ToggleCalendar()
						a.bump()
					})
				})
				a.bareIcon("搜尋", searchIcon, 24, nil, a.openSearch)
			})
		})
	})
}

func (a *app) streakChip(material func() float32) {
	chip := func() screen.StreakChip {
		a.rev.Get()
		return a.state.StreakChip()
	}
	color := a.color(func(r roles) s.Color {
		if chip().Today {
			return r.Accent
		}
		return r.TextMuted
	})
	el := ui.Row().Key("streak").Style(s.Height(chipHeight), s.Padding(0, 12, 0, 8), s.Gap(4), s.Align(s.Center)).
		Role(ui.RoleImage).Label(func() string { return chip().Label })
	a.smoothBox(el, func(r roles) s.Color {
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
		a.pickYear.Set(yearOf(a.state.Month))
		a.monthOpen.Update(func(open bool) bool { return !open })
	}).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
			ui.Text(func() string { return screen.MonthLabel(a.month()) }).Style(s.FontSize(17), s.FontWeight(s.Semibold), s.SingleLine(true))
			ui.Icon(downIcon).Style(s.FontSize(14), s.Rotate(func() float32 {
				if a.monthOpen.Get() {
					return 180
				}
				return 0
			}), ui.Animate(&ui.Transition{Animation: motion("selection").animation(), Pose: true}))
		})
		ui.Show(compact, func() {
			ui.Text(func() string {
				a.rev.Get()
				return a.state.Home.Summary()
			}).Key("summary").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true),
				ui.Animate(enterExit("empty-enter", "empty-exit", ui.Transition{Opacity: true})), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)))
		})
	})
}

func (a *app) monthPicker() {
	c := ui.Current()
	ui.Show(a.monthOpen.Get, func() {
		ui.Row().Key("month-scrim").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Background(s.RGBA(0, 0, 0, 0.4)),
			ui.Animate(enterExit("grow-from-control", "dialog-into-control", ui.Transition{Opacity: true})), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0))).
			OnClick(func() { a.monthOpen.Set(false) })
		panel := ui.Column().Key("month-panel").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Padding(4, pageX, 16), s.Gap(12),
			ui.Animate(enterExit("grow-from-control", "dialog-into-control", ui.Transition{Opacity: true, Pose: true})),
			s.Origin(0.5, 0), s.Enter(s.Opacity(0), s.Scale(0.16)), s.Exit(s.Opacity(0), s.Scale(0.16))).Role(ui.RoleDialog).Label("選擇月份")
		a.smoothFill(panel, raised, 0, 0, dialogRadius, dialogRadius).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(tapTarget), s.Align(s.Center)).Children(func() {
				a.bareIcon("前一年", previousIcon, 20, nil, func() { a.pickYear.Update(func(y int) int { return y - 1 }) }).Style(s.Margin(0, 0, 0, -12))
				ui.Textf("%d 年", a.pickYear).Style(s.FontSize(17), s.FontWeight(s.Semibold))
				a.bareIcon("後一年", nextIcon, 20, nil, func() { a.pickYear.Update(func(y int) int { return y + 1 }) }).
					Disabled(func() bool { return a.pickYear.Get() >= yearOf(a.state.ThisMonth()) })
				ui.Spacer()
				a.chip("this-month", "本月", func() bool { return false }, false, func() { a.pickMonth(a.state.ThisMonth()) })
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
	picked := func() int {
		m := a.month()
		if yearOf(m) != a.pickYear.Get() {
			return -1
		}
		n, _ := strconv.Atoi(m[5:])
		return n - 1
	}
	ui.Box().Key("months").Style(s.Width(s.Fill), s.Position(s.Relative), s.Columns(s.Repeat(4, s.Fr(1))), s.AutoRows(s.Tracks(s.Fixed(monthCell))), s.Gap(8)).Children(func() {
		a.smoothBox(ui.Row().Key("month-indicator").Style(s.Position(s.Absolute), s.Height(monthCell),
			s.Width(func() s.Length { return s.Px(cellWidth()) }),
			s.Left(func() s.Length { return s.Px(float32(max(picked(), 0)%4) * (cellWidth() + 8)) }),
			s.Top(func() s.Length { return s.Px(float32(max(picked(), 0)/4) * (monthCell + 8)) }),
			s.Opacity(func() float32 {
				if picked() < 0 {
					return 0
				}
				return 1
			}),
			ui.Animate(&ui.Transition{Animation: motion("indicator").animation(), Position: true, Opacity: true})), accent, nil, capsule)
		for i := range 12 {
			on := func() bool { return picked() == i }
			month := func() string { return fmt.Sprintf("%04d-%02d", a.pickYear.Get(), i+1) }
			off := func() bool { return !a.state.CanShowMonth(month()) }
			ui.Row().Key(fmt.Sprint("month-", i+1)).Style(s.Height(monthCell), s.Justify(s.Center), s.Align(s.Center), s.Disabled(s.Opacity(0.4))).
				Role(ui.RoleButton).Label(fmt.Sprintf("%d 月", i+1)).Checked(on).Disabled(off).Focusable().OnClick(func() {
				if off() {
					return
				}
				a.platform.Haptic(HapticSelection)
				a.pickMonth(ui.Untrack(month))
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

func (a *app) pickMonth(month string) {
	a.monthOpen.Set(false)
	if month != a.state.Month {
		a.showMonth(month)
		return
	}
	a.state.PickDay("")
	a.bump()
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
	el := ui.Column().Key("ring").Style(s.Position(s.Absolute), s.Top(8), s.Width(ringSize), s.Height(ringSize),
		s.Left(func() s.Length { return s.Px((c.Size().Get().Width - 2*pageX - ringSize) / 2) }),
		s.Justify(s.Center), s.Align(s.Center), s.Pressed(s.Opacity(0.8))).
		Role(ui.RoleButton).Label(label).Focusable().OnClick(func() {
		a.platform.Haptic(HapticSelection)
		a.state.ToggleRing()
		a.bump()
	}).Draw(func(p *ui.Painter, r ui.Rect) { a.paintRing(p, r, ui.Untrack(ring)) })
	ui.Effect(func() {
		ring()
		a.look.Get()
		el.Repaint()
	})
	el.Children(func() {
		ui.Text(func() string { return ring().Label }).Style(s.Height(18), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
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
				a.smoothBox(ui.Row().Style(s.Width(6), s.Height(6)), func(r roles) s.Color {
					if ring().Mode == mode {
						return r.Text
					}
					return r.Border
				}, nil, circle)
			}
		})
	})
}

func (a *app) paintRing(p *ui.Painter, box ui.Rect, r screen.Ring) {
	rl := ui.Untrack(a.look.Get).of(p.Theme().Dark)
	cx, cy := box.X+box.W/2, box.Y+box.H/2
	arc := func(from, to float32, color s.Color) {
		if to <= from {
			return
		}
		steps := max(2, int((to-from)*120))
		path := new(ui.Path).Cap(ui.ButtCap)
		for i := 0; i <= steps; i++ {
			t := float64(from + (to-from)*float32(i)/float32(steps))
			angle := t*2*math.Pi - math.Pi/2
			x, y := cx+ringRadius*float32(math.Cos(angle)), cy+ringRadius*float32(math.Sin(angle))
			if i == 0 {
				path.MoveTo(x, y)
			} else {
				path.LineTo(x, y)
			}
		}
		p.StrokePath(path, ringBand, color)
	}
	p.StrokePath(new(ui.Path).Circle(cx, cy, ringRadius), ringBand, rl.Surface)
	gap := float32(ringSegmentGap) / (2 * math.Pi * ringRadius)
	switch r.Mode {
	case screen.RingBalance:
		switch {
		case r.IncomeShare == 1:
			arc(0, 1, rl.Income)
		case r.ExpenseShare == 1:
			arc(0, 1, rl.Expense)
		case r.IncomeShare > 0:
			arc(gap/2, r.IncomeShare-gap/2, rl.Income)
			arc(r.IncomeShare+gap/2, 1-gap/2, rl.Expense)
		}
	default:
		color := rl.Accent
		if r.Danger {
			color = rl.Danger
		}
		arc(0, r.Used, color)
	}
}

func (a *app) dayCard(d screen.HomeDay, none string) {
	a.card("day-"+d.Date, func() {
		a.cardHead(d.Label, func() {
			if d.Total != nil {
				a.money(*d.Total, 17, s.FontWeight(s.Semibold))
			}
		})
		if len(d.Rows) == 0 && none != "" {
			ui.Row().Key("none").Style(s.Width(s.Fill), s.Height(listRow), s.Justify(s.Center), s.Align(s.Center), s.Position(s.Relative)).Children(func() {
				ui.Text(none).Style(s.FontSize(17), s.TextColor(s.Palette.TextMuted))
			})
		}
		a.txRows(d.Rows)
	})
}

func (a *app) cardHead(title string, total func()) {
	ui.Row().Key("head").Style(s.Width(s.Fill), s.Height(tapTarget), s.Padding(0, 16), s.Align(s.Center), s.Gap(12), s.Position(s.Relative)).Children(func() {
		ui.Text(title).Style(s.Grow(1), s.FontSize(17), s.FontWeight(s.Semibold), s.SingleLine(true))
		total()
		hairline(16)
	})
}

func (a *app) txRows(rows []screen.HomeRow) {
	for i, r := range rows {
		line := float32(0)
		if i < len(rows)-1 {
			line = iconLine
		}
		a.txRow(r, line)
	}
}

func (a *app) money(m screen.Money, size float32, extra ...s.Attr) {
	color := a.color(func(r roles) s.Color {
		switch m.Tone {
		case screen.ToneIncome:
			return r.Income
		case screen.ToneExpense:
			return r.Expense
		}
		return r.Text
	})
	ui.Text(m.Text).Style(append([]s.Attr{s.FontSize(size), s.TextColor(color), s.SingleLine(true), s.NoShrink(true)}, extra...)...)
}

func (a *app) txRow(r screen.HomeRow, line float32) {
	var row ui.Element
	height := float32(listRow)
	if r.Detail == "" && r.HomeNote == "" {
		height = singleRow
	}
	if r.DeleteID != "" {
		row = a.swipeRow(swipe{key: "swipe-" + r.Key, label: "刪除" + r.Title, text: "刪除", icon: deleteIcon, danger: true, line: line, height: height, act: func() {
			a.askDelete(r.DeleteID)
		}})
	} else {
		ui.Box().Key(r.Key).Style(s.Width(s.Fill), s.Height(height), s.Position(s.Relative), s.NoShrink(true)).Children(func() {
			row = ui.Row().Key("row")
			if line > 0 {
				hairline(line)
			}
		})
	}
	row.Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 16), s.Align(s.Center), s.Gap(12), s.Pressed(s.Opacity(0.6)))
	if r.TxID != "" {
		row.Role(ui.RoleButton).Label(r.Title).Focusable().OnClick(func() {
			a.state.OpenTransaction(r.TxID)
			a.bump()
		})
	}
	row.Children(func() { a.txRowContent(r) })
}

func (a *app) txRowContent(r screen.HomeRow) {
	note := func(text string) {
		if text != "" {
			ui.Text(text).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		}
	}
	icon, color := categoryIcon(r.Icon), a.swatch(r.Swatch)
	if r.Transfer {
		icon, color = transferIcon, a.color(func(r roles) s.Color { return r.TextMuted })
	}
	ui.Icon(icon).Style(s.FontSize(24), s.TextColor(color), s.NoShrink(true))
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text(r.Title).Style(s.Shrink(1), s.MinWidth(0), s.FontSize(17), s.FontWeight(s.Medium), s.SingleLine(true))
			if r.Recurring {
				ui.Icon(repeatIcon).Label("定期交易").Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			}
		})
		note(r.Detail)
	})
	ui.Column().Style(s.Align(s.End), s.NoShrink(true)).Children(func() {
		a.money(r.Amount, 17)
		note(r.HomeNote)
	})
}

func (a *app) askDelete(txID string) {
	a.deletingTx = txID
	a.askingTxDelete.Set(true)
}

func (a *app) deleteTransaction() {
	a.askingTxDelete.Set(false)
	sub, err := a.state.DeleteTransaction(a.deletingTx)
	a.deletingTx = ""
	if err != nil {
		a.platform.Haptic(HapticError)
		a.showError("沒有刪除：" + err.Error())
		return
	}
	a.platform.Haptic(HapticWarning)
	a.write(sub, "已刪除", func(error) {})
}

func (a *app) homeCalendar(pg *pager, slot string) {
	c := ui.Current()
	var cal screen.Calendar
	calNow := func() screen.Calendar {
		if pg.current.Get() == slot {
			a.rev.Get()
			cal = a.state.MonthCalendar()
		}
		return cal
	}
	notes := func() [6][7]screen.CalendarDay {
		w := calNow().Weeks
		for i := range w {
			for j := range w[i] {
				w[i][j].Today = false
			}
		}
		return w
	}
	ui.DynamicOn(notes, func(weeks [6][7]screen.CalendarDay) {
		days := map[string]screen.CalendarDay{}
		for _, w := range weeks {
			for _, d := range w {
				if d.Date != "" {
					days[d.Date] = d
				}
			}
		}
		ui.Column().Key("calendar").Style(s.Width(s.Fill), s.Padding(0, pageX, 16)).Children(func() {
			a.monthGrid(ui.Untrack(a.month), func() string { return calNow().Picked }, a.state.Today, func(date string) {
				a.platform.Haptic(HapticSelection)
				a.state.PickDay(date)
				a.bump()
			}, dayCell{
				row: calendarRow, size: calendarDot,
				width: func() float32 { return c.Size().Get().Width - 2*pageX },
				note:  func(date string) screen.Money { return days[date].Net },
				off:   func(date string) bool { return days[date].Future },
			})
		})
	})
	pg.whileCurrent(slot, a.rev.Get, func() {
		ui.Column().Key("picked-day").Style(s.Width(s.Fill), s.Padding(0, pageX)).Children(func() {
			a.dayCard(a.state.MonthCalendar().Day, "這天沒有交易")
		})
	})
}

func (a *app) openSearch() {
	a.monthOpen.Set(false)
	a.state.OpenSearch()
	a.bump()
}

func (a *app) closeSearch() {
	a.state.CloseSearch()
	a.searchText.Set("")
	a.bump()
}

func (a *app) transactionSearch() {
	safe := ui.Current().SafeArea()
	ui.Show(func() bool {
		a.rev.Get()
		return a.state.SearchOpen
	}, func() {
		ui.Watch(a.searchText.Get, func(text, _ string) { a.search(text) })
		ui.Overlay(func() {
			ui.Column().Key("search-page").Style(
				s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
				s.Background(s.Palette.Background),
				s.Padding(func() s.Edges { return s.Pad(safe.Get().Top, 0, 0, 0) }),
				ui.Animate(enterExit("slide-in", "slide-out", ui.Transition{Pose: true})),
				s.Enter(s.TranslatePercent(100, 0)), s.Exit(s.TranslatePercent(100, 0)),
			).Role(ui.RoleDialog).Label("搜尋").Modal().OverlayShortcut(0, ui.KeyEscape, a.closeSearch).Children(func() {
				ui.Row().Key("search-bar").Style(s.Width(s.Fill), s.Height(56), s.Align(s.Center), s.Gap(4), s.Padding(0, pageX, 0, 4), s.NoShrink(true)).Children(func() {
					a.bareIcon("返回", previousIcon, 24, nil, a.closeSearch)
					a.searchBox()
				})
				ui.ScrollView().Key("search-results").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
					ui.Dynamic(func() {
						a.rev.Get()
						a.searchResults()
					})
					ui.Column().Style(s.Width(s.Fill), s.Height(func() s.Length { return s.Px(max(safe.Get().Bottom, 16)) }), s.NoShrink(true))
				})
			})
		})
	})
}

func (a *app) searchBox() {
	focused := ui.NewSignal(false)
	box := ui.Row().Key("search-field").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(48), s.Padding(0, 0, 0, 12), s.Gap(8), s.Align(s.Center))
	a.smoothBox(box, surface, func() ringKind {
		if focused.Get() {
			return ringAccent
		}
		return ringNone
	}, inputRadius).Children(func() {
		ui.Icon(searchIcon).Style(s.FontSize(18), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.TextInputBase(a.searchText).Placeholder("品項、店家、備註、標籤").ReturnKey(ui.ReturnSearch).AutoFocus().OnFocus(func(on bool) { focused.Set(on) }).Label("搜尋交易").
			Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(48), s.FontSize(17), s.Background(s.Transparent))
		ui.Show(func() bool { return a.searchText.Get() != "" }, func() {
			a.bareIcon("清除", closeIcon, 18, a.color(func(r roles) s.Color { return r.TextMuted }), func() { a.searchText.Set("") })
		})
	})
}

func (a *app) searchResults() {
	r := a.state.Search
	switch {
	case a.state.SearchQuery == "":
		ui.Text("搜尋全部期間的交易").Style(s.Width(s.Fill), s.Padding(24, pageX), s.TextAlign(s.Center), s.FontSize(15), s.TextColor(s.Palette.TextMuted))
	case r.Error != "":
		a.emptyState(emptyPage, warningIcon, "搜尋不了", r.Error, &emptyAction{label: "重試", icon: refreshIcon, secondary: true, do: func() {
			a.state.Search.Ready = false
			a.search(a.searchText.Peek())
		}})
	case r.Ready && len(r.Groups) == 0:
		a.emptyState(emptyPage, searchIcon, "沒有符合「"+a.state.SearchQuery+"」的交易", "試試店家、標籤或備註裡的字。", &emptyAction{label: "清除搜尋", secondary: true, do: func() { a.searchText.Set("") }})
	case r.Ready && len(r.Groups) > 0:
		ui.Row().Key("found").Style(s.Width(s.Fill), s.Padding(8, pageX, 16)).Children(func() {
			ui.Text(r.Count).Style(s.Grow(1), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			ui.Text(r.Total).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		})
		ui.Column().Key("groups").Style(s.Width(s.Fill), s.Gap(16), s.Padding(0, pageX)).Children(func() {
			for _, g := range r.Groups {
				a.card("found-"+g.Key, func() {
					a.cardHead(g.Head, func() {
						ui.Text(g.Total).Style(s.FontSize(17), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true))
					})
					a.txRows(g.Rows)
				})
			}
		})
	}
}
