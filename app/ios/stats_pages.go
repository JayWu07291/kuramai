package main

import (
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type statsUI struct {
	step         float32
	rangeStep    float32
	budgetStep   float32
	busy         *ui.Signal[bool]
	askingDelete *ui.Signal[bool]
	totalShake   *ui.Animated
	seq          atomic.Uint64
}

const statsPageDepth = 3

func (a *app) statsPages() {
	for depth := range statsPageDepth {
		ui.DynamicOn(func() screen.StatsPage {
			if st := a.state.StatsPages(); len(st) > depth {
				return st[depth]
			}
			return screen.StatsPage{Kind: -1}
		}, func(p screen.StatsPage) {
			switch p.Kind {
			case screen.StatsPageCategory:
				a.statsCategoryPage(p)
			case screen.StatsPageList:
				a.statsListPage(p)
			case screen.StatsPageMerchants:
				a.statsMerchantsPage()
			}
		})
	}
	ui.DynamicOn(func() bool { return a.state.StatsRangeDraft() != nil }, func(open bool) {
		if open {
			a.bottomSheet("自訂期間", a.state.CloseStatsRange, a.statsRangeSheet)
		}
	})
}

func (a *app) statsHeader(detail func() screen.StatsDetail) {
	ui.Column().Key("header").Style(s.Width(s.Fill), s.Padding(8, pageX, 0), s.Gap(4), s.NoShrink(true)).Children(func() {
		ui.Text(func() string { return detail().Label }).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.Text(func() string { return detail().Big }).Style(s.FontSize(28), s.FontWeight(s.Bold), s.SingleLine(true))
		ui.Text(func() string { return detail().Small }).Style(s.Height(18), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	})
}

func (a *app) statsPageScroll(key string, body func()) {
	ui.ScrollView().Scrollbars(false).Key(key).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		body()
		floatClearanceSpace()
	})
}

func (a *app) statsCategoryPage(p screen.StatsPage) {
	detail := func() screen.StatsDetail { return a.state.StatsCategoryPage(p.CategoryID) }
	a.pushPageOf("stats-category", func() string { return detail().Title }, a.state.CloseStatsPage, nil, func() {
		a.statsPageScroll("category-scroll", func() {
			a.statsHeader(detail)
			ui.Row().Key("proportion").Style(s.Width(s.Fill), s.Height(12), s.Padding(0, pageX), s.Margin(20, 0, 0), s.Gap(4)).
				Role(ui.RoleImage).Label(func() string {
				var parts []string
				for _, r := range detail().Rows {
					parts = append(parts, r.Name+" "+r.Detail)
				}
				return strings.Join(parts, "、")
			}).Children(func() {
				ui.For(func() []screen.StatsPart { return detail().Parts }, func(part screen.StatsPart) string { return part.ID }, func(part screen.StatsPart) {
					parts := func() []screen.StatsPart { return detail().Parts }
					share := func() float32 {
						for _, x := range parts() {
							if x.ID == part.ID {
								return x.Share
							}
						}
						return 0
					}
					a.roundedBox(ui.Row().Key("part").Style(s.Height(12), s.Basis(0), s.Grow(func() float32 { return max(share(), 0.001) })),
						func(r roles) s.Color { return swatchOf(r, part.Swatch) }, nil, 6)
				})
			})
			ui.Column().Key("subs").Style(s.Width(s.Fill), s.Padding(24, pageX, 0)).Children(func() {
				a.card("subs-card", func() {
					rows := func() []screen.StatsRow { return detail().Rows }
					ui.For(rows, func(r screen.StatsRow) string { return r.ID }, func(r screen.StatsRow) {
						a.statRow(statRowSpec{row: r, label: r.Name + " " + r.Amount, icon: categoryIcon(r.Icon), swatch: r.Swatch,
							line: lineUnlessLast(rows, func(x screen.StatsRow) string { return x.ID }, r.ID, iconLine),
							open: func() {
								a.state.OpenStatsPage(screen.StatsPage{Kind: screen.StatsPageList, CategoryID: p.CategoryID, SubcategoryID: r.ID})
							}})
					})
				})
			})
		})
	})
}

func (a *app) statsListPage(p screen.StatsPage) {
	list := func() screen.StatsList { return a.state.StatsList(p) }
	a.pushPageOf("stats-list", func() string { return list().Title }, a.state.CloseStatsPage, nil, func() {
		a.statsPageScroll("list-scroll", func() {
			a.statsHeader(func() screen.StatsDetail { return list().StatsDetail })
			ui.Row().Style(s.Height(24), s.NoShrink(true))
			ui.DynamicOn(func() screen.StatsStage { return list().Stage }, func(stage screen.StatsStage) {
				switch stage {
				case screen.StatsLoading:
					ui.Column().Style(s.Width(s.Fill), s.Padding(0, pageX)).Children(func() {
						a.bone("rows", 0, 2*listRow, cardRadius, surface, s.Width(s.Fill))
					})
				case screen.StatsFailed:
					a.emptyState(emptyPage, warningIcon, "讀不到交易", ui.Untrack(list).Error,
						&emptyAction{label: "重試", icon: refreshIcon, secondary: true, busy: a.stats.busy.Get, do: a.retryStats})
				default:
					a.cardList("stats-rows", fmt.Sprint("stats-", p), func() []cardItem { return searchItems(list().Groups) })
				}
			})
		})
	})
}

func (a *app) statsMerchantsPage() {
	all := func() screen.StatsDetail { return a.state.StatsNow().AllMerchants() }
	a.pushPageOf("stats-merchants", func() string { return all().Title }, a.state.CloseStatsPage, nil, func() {
		a.statsPageScroll("merchants-scroll", func() {
			a.statsHeader(all)
			ui.Column().Key("all").Style(s.Width(s.Fill), s.Padding(24, pageX, 0)).Children(func() {
				a.card("all-card", func() {
					rows := func() []screen.StatsRow { return all().Rows }
					ui.For(rows, func(r screen.StatsRow) string { return r.ID }, func(r screen.StatsRow) {
						a.statRow(statRowSpec{row: r, label: r.Name + " " + r.Amount, icon: storeIcon,
							line: lineUnlessLast(rows, func(x screen.StatsRow) string { return x.ID }, r.ID, iconLine),
							open: func() { a.state.OpenStatsPage(screen.StatsPage{Kind: screen.StatsPageList, MerchantID: r.ID}) }})
					})
				})
			})
		})
	})
}

func (a *app) statsRangeSheet() {
	d := ui.Untrack(a.state.StatsRangeDraft)
	if d == nil {
		return
	}
	ui.Row().Key("chips").Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.For(a.state.RangeChips, func(c screen.RangeChip) string { return c.Label }, func(c screen.RangeChip) {
			on := func() bool {
				for _, x := range a.state.RangeChips() {
					if x.Label == c.Label {
						return x.On
					}
				}
				return false
			}
			a.chip("chip-"+c.Label, c.Label, on, true, func() { a.state.ChooseRangeChip(c) })
		})
	})
	ui.Row().Key("fields").Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		for _, f := range []struct {
			label, which string
			date         *ui.Signal[string]
		}{{"開始", screen.RangeStart, d.Start}, {"結束", screen.RangeEnd, d.End}} {
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(8)).Children(func() {
				sectionTitle(f.label)
				on := func() bool { return d.Focus.Get() == f.which }
				a.roundedBox(ui.Row().Key("field-"+f.which).Style(s.Width(s.Fill), s.Height(48), s.Padding(0, 16), s.Align(s.Center)),
					raised, func() ringKind {
						if on() {
							return ringAccent
						}
						return ringNone
					}, inputRadius).Role(ui.RoleButton).Label(func() string { return f.label + " " + screen.SlashDate(f.date.Get()) }).Checked(on).Focusable().
					OnClick(func() { a.state.FocusRange(f.which) }).Children(func() {
					ui.Text(func() string { return screen.SlashDate(f.date.Get()) }).Style(s.FontSize(17))
				})
			})
		}
	})
	st := a.state.RangeViewStepper
	ui.Row().Key("month-nav").Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
		a.bareIcon("上個月", previousIcon, 20, nil, func() {
			if st().CanPrev {
				a.stats.rangeStep = -1
				a.state.StepRangeView(-1)
			}
		}).Disabled(func() bool { return !st().CanPrev })
		ui.Text(func() string { return st().Label }).Style(s.Grow(1), s.TextAlign(s.Center), s.FontSize(17), s.FontWeight(s.Semibold))
		a.bareIcon("下個月", nextIcon, 20, nil, func() {
			if st().CanNext {
				a.stats.rangeStep = 1
				a.state.StepRangeView(1)
			}
		}).Disabled(func() bool { return !st().CanNext })
	})
	ui.DynamicOn(d.View.Get, func(month string) { a.rangeGrid(d, month) })
	ui.Row().Style(s.Width(s.Fill)).Children(func() {
		a.pill("套用", true, false, nil, a.applyStatsRange)
	})
}

func (a *app) rangeGrid(d *screen.RangeDraft, month string) {
	weeks := screen.MonthWeeks(month)
	days := s.Columns(s.Repeat(7, s.Fr(1)))
	attrs := []s.Attr{s.Width(s.Fill), s.Gap(4)}
	if a.stats.rangeStep != 0 {
		attrs = append(attrs, daySlide(a.stats.rangeStep)...)
		a.stats.rangeStep = 0
	}
	ui.Column().Key("range-" + month).Style(attrs...).Children(func() {
		ui.Box().Style(s.Width(s.Fill), days).Children(func() {
			for _, name := range weekdayNames {
				ui.Text(name).Style(s.TextAlign(s.Center), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			}
		})
		ui.Box().Style(s.Width(s.Fill), days, s.AutoRows(s.Tracks(s.Fixed(tapTarget)))).Children(func() {
			before, after := adjacentDays(month, weeks)
			for w, week := range weeks {
				for i, date := range week {
					if date == "" {
						faint := before[i]
						if w > 0 {
							faint = after[w*7+i]
						}
						ui.Text(faint).Key(fmt.Sprint("faint-", w, "-", i)).Style(s.Height(tapTarget), s.Width(s.Fill), s.TextAlign(s.Center), s.Padding(12, 0, 0),
							s.FontSize(15), s.TextColor(s.Palette.TextMuted), s.Opacity(0.4))
						continue
					}
					a.rangeDay(d, date, i)
				}
			}
		})
	})
}

func adjacentDays(month string, weeks [6][7]string) (before map[int]string, after map[int]string) {
	before, after = map[int]string{}, map[int]string{}
	prev := screen.MonthWeeks(screen.ShiftMonth(month, -1))
	var last string
	for _, week := range prev {
		for _, date := range week {
			if date != "" {
				last = date
			}
		}
	}
	lastDay, _ := strconv.Atoi(last[8:])
	lead := 0
	for lead < 7 && weeks[0][lead] == "" {
		lead++
	}
	for i := range lead {
		before[i] = strconv.Itoa(lastDay - lead + 1 + i)
	}
	n := 1
	for w := 1; w < len(weeks); w++ {
		for i, date := range weeks[w] {
			if date == "" {
				after[w*7+i] = strconv.Itoa(n)
				n++
			}
		}
	}
	return before, after
}

func (a *app) rangeDay(d *screen.RangeDraft, date string, col int) {
	end := func() bool { return date == d.Start.Get() || date == d.End.Get() }
	inside := func() bool { return date > d.Start.Get() && date < d.End.Get() }
	span := func() bool { return d.Start.Get() != d.End.Get() }
	off := func() bool { return a.state.RangeDayOff(date) }
	today := date == a.today()
	day, _ := strconv.Atoi(date[8:])
	cell := ui.Row().Key("day-"+date).Style(s.Width(s.Fill), s.Height(tapTarget), s.Justify(s.Center), s.Align(s.Center), s.Position(s.Relative),
		s.Dynamic(func() s.Attr {
			if off() {
				return s.Opacity(0.4)
			}
			return s.Attr{}
		})).Role(ui.RoleButton).Label(func() string {
		label := dayName(date)
		if today {
			label += "，今天"
		}
		return label
	}).Checked(end).Disabled(off).Focusable().OnClick(func() {
		if !ui.Untrack(off) {
			a.platform.Haptic(HapticSelection)
			a.state.PickRangeDay(date)
		}
	})
	cell.Children(func() {
		ui.Show(func() bool { return span() && (inside() || end()) }, func() {
			left, right := float32(0), float32(0)
			radius := func() []float32 {
				first := date == d.Start.Peek() || col == 0
				last := date == d.End.Peek() || col == 6
				r := []float32{0, 0, 0, 0}
				if first {
					r[0], r[3] = capsule, capsule
				}
				if last {
					r[1], r[2] = capsule, capsule
				}
				return r
			}()
			a.rounded(ui.Row().Key("strip").Style(s.Position(s.Absolute), s.Left(left), s.Right(right), s.Top(4), s.Bottom(4)),
				func(r roles) s.Color { return r.Accent.Alpha(0.16) }, radius...)
		})
		a.roundedBox(ui.Row().Key("dot").Style(s.Width(36), s.Height(36), s.Justify(s.Center), s.Align(s.Center),
			ui.Animate(&ui.Transition{Animation: motion("selection").animation(), Colors: true})), func(r roles) s.Color {
			if end() {
				return r.Accent
			}
			return s.Transparent
		}, nil, circle).Children(func() {
			ui.Text(strconv.Itoa(day)).Style(s.FontSize(15), ui.Animate(&ui.Transition{Animation: motion("selection").animation(), Colors: true}), s.TextColor(a.color(func(r roles) s.Color {
				switch {
				case end():
					return r.AccentText
				case today:
					return r.Accent
				}
				return r.Text
			})), s.Dynamic(func() s.Attr {
				if end() || today {
					return s.FontWeight(s.Semibold)
				}
				return s.Attr{}
			}))
		})
	})
}
