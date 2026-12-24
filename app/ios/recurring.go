package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type recurringPick int

const (
	pickNone recurringPick = iota
	pickSubcategory
	pickAccount
	pickToAccount
	pickMerchant
)

type recurringUI struct {
	pad        *ui.Signal[bool]
	pick       *ui.Signal[recurringPick]
	schedule   *ui.Signal[bool]
	askingStop *ui.Signal[bool]
	askingPast *ui.Signal[bool]
	itemOpen   *ui.Signal[bool]
	itemDraft  *ui.Signal[string]
	kindDir    *ui.Signal[float32]
	freqDir    *ui.Signal[float32]
}

func (a *app) initRecurringSignals() {
	a.recurring = recurringUI{
		pad: ui.NewSignal(false), pick: ui.NewSignal(pickNone), schedule: ui.NewSignal(false),
		askingStop: ui.NewSignal(false), askingPast: ui.NewSignal(false), itemOpen: ui.NewSignal(false), itemDraft: ui.NewSignal(""),
		kindDir: ui.NewSignal(float32(1)), freqDir: ui.NewSignal(float32(1)),
	}
}

func (a *app) resetRecurringOverlays() {
	a.recurring.pad.Set(false)
	a.recurring.pick.Set(pickNone)
	a.recurring.schedule.Set(false)
	a.recurring.askingStop.Set(false)
	a.recurring.askingPast.Set(false)
	a.recurring.itemOpen.Set(false)
}

const (
	weekdayDot   = 40
	formLabelW   = 64
	recurringDay = 31
)

var recurringKinds = []struct {
	kind  rules.Kind
	label string
}{{rules.KindExpense, "支出"}, {rules.KindIncome, "收入"}, {rules.KindTransfer, "轉帳"}}

var recurringFreqs = []struct {
	freq  rules.RecurringFreq
	label string
}{{rules.FreqWeekly, "每週"}, {rules.FreqMonthly, "每月"}, {rules.FreqYearly, "每年"}}

var recurringEnds = []struct {
	end   rules.RecurringEndKind
	label string
}{{rules.EndNever, "不結束"}, {rules.EndUntil, "到某天"}, {rules.EndCount, "次數"}}

func thirdWidth() float32 { return (ui.Current().Size().Get().Width - 2*pageX - 8) / 3 }

func (a *app) recurringPages() {
	ui.Show(a.state.RecurringOpen, a.recurringPage)
	ui.Watch(a.state.RecurringState.RecurringForm.Get, func(f, _ *screen.RecurringForm) {
		if f == nil {
			a.resetRecurringOverlays()
		}
	})
	ui.DynamicOn(a.state.RecurringState.RecurringForm.Get, func(f *screen.RecurringForm) {
		if f == nil {
			return
		}
		a.pushPage("recurring-form", f.Title(), a.state.CloseRecurringForm, nil, func() { a.recurringForm(f) })
		ui.Show(func() bool { return a.recurring.pick.Get() != pickNone }, func() { a.recurringPicker(f) })
		ui.Show(a.recurring.schedule.Get, func() { a.recurringSchedule(f) })
		a.recurringDialogs(f)
	})
}

func (a *app) recurringPage() {
	groups := a.state.RecurringGroups
	a.pushPage("recurring-page", "定期交易", a.state.CloseRecurring, func() {
		ui.Show(func() bool { return len(groups()) > 0 }, func() {
			a.bareIcon("新增定期交易", addIcon, 24, nil, a.state.NewRecurring)
		})
	}, func() {
		a.statsPageScroll("recurring-scroll", func() {
			ui.Show(func() bool { return len(groups()) == 0 }, func() {
				a.emptyState(emptyPage, repeatIcon, "還沒有定期交易", "房租、訂閱這類固定的帳，設好後打開 APP 就會自動記上。",
					&emptyAction{label: "新增定期交易", do: a.state.NewRecurring})
			})
			ui.For(groups, func(g screen.RecurringGroup) string { return g.Label }, func(g screen.RecurringGroup) {
				ui.Column().Key("group-"+g.Label).Style(s.Width(s.Fill), s.Gap(8), s.Padding(16, pageX, 0)).Children(func() {
					cardTitle(g.Label)
					a.card("recurring-card", func() {
						rows := func() []screen.RecurringRow {
							for _, x := range groups() {
								if x.Label == g.Label {
									return x.Rows
								}
							}
							return nil
						}
						ui.For(rows, func(r screen.RecurringRow) string { return r.ID }, func(r screen.RecurringRow) {
							a.recurringRow(r, lineUnlessLast(rows, func(x screen.RecurringRow) string { return x.ID }, r.ID, iconLine))
						})
					})
				})
			})
		})
	})
}

func (a *app) recurringRow(r screen.RecurringRow, line func() float32) {
	muted := a.color(func(rl roles) s.Color { return rl.TextMuted })
	ui.Row().Key("rule-"+r.ID).Style(s.Width(s.Fill), s.Height(listRow), s.Padding(0, 12, 0, 16), s.Gap(12), s.Align(s.Center), s.Position(s.Relative),
		s.Pressed(s.Opacity(0.6))).Role(ui.RoleButton).Label(r.Title + "，" + detailLabel(r.Detail)).Focusable().
		OnClick(func() { a.state.EditRecurring(r.ID) }).Children(func() {
		icon, color := transferIcon, muted
		if !r.Transfer {
			icon = categoryIcon(r.Icon)
			if !r.Stopped {
				color = a.swatch(r.Swatch)
			}
		}
		ui.Icon(icon).Style(s.FontSize(24), s.TextColor(color), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			title := []s.Attr{s.FontSize(17), s.FontWeight(s.Medium), s.SingleLine(true)}
			if r.Stopped {
				title = append(title, s.TextColor(muted))
			}
			ui.Text(r.Title).Style(title...)
			ui.Text(r.Detail).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		amount := []s.Attr{s.FontSize(17), s.NoShrink(true)}
		if r.Stopped {
			amount = append(amount, s.TextColor(muted))
		}
		ui.Text(r.Amount).Style(amount...)
		ui.Icon(nextIcon).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		hairlineOf(line)
	})
}

func detailLabel(detail string) string {
	out := []rune{}
	for _, c := range detail {
		if c == '・' {
			out = append(out, '，')
			continue
		}
		out = append(out, c)
	}
	return string(out)
}

func (a *app) recurringForm(f *screen.RecurringForm) {
	sending := func() bool { return f.Change.Get().State == screen.ChangeSending }
	ui.ScrollView().Scrollbars(false).Key("recurring-form-scroll").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(24), s.Padding(8, pageX, 24)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				formLabel("種類")
				var segs []segment
				for _, k := range recurringKinds {
					segs = append(segs, segment{key: string(k.kind), label: k.label,
						on: func() bool { return f.Kind.Get() == k.kind }, pick: func() {
							a.recurring.kindDir.Set(direction(kindIndex(f.Kind.Peek()), kindIndex(k.kind)))
							f.SetKind(k.kind)
						}})
				}
				a.segmented("種類", thirdWidth, segs)
			})
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() { a.recurringContent(f) })
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() { a.recurringPeriod(f) })
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				a.dateFieldUpTo("開始日", f.Start, true, true, nil, nil, nil)
			})
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() { a.recurringEnd(f) })
			ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Margin(-8, 0, 0)).Children(func() {
				a.recurringNext(f)
				ui.Show(func() bool { return f.PastNote() != "" }, func() {
					ui.Text(f.PastNote).Style(s.Padding(0, 16), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				})
			})
			if f.Editing() {
				ui.DynamicOn(f.Stopped, func(stopped bool) {
					ui.Row().Style(s.Width(s.Fill), s.Margin(8, 0, 0)).Children(func() {
						if stopped {
							a.iconPill(a.pillOf("重新開始", pillPage, false, sending, a.resumeRecurring), repeatIcon, false)
						} else {
							a.iconPill(a.pillOf("停止", pillPage, true, sending, func() { a.recurring.askingStop.Set(true) }), closeIcon, true)
						}
					})
				})
			}
		})
	})
	ui.Show(a.recurring.pad.Get, func() {
		panel := ui.Column().Key("recurring-pad").Style(s.Width(s.Fill), s.Gap(8), s.Padding(bottomPad(0, 0)),
			ui.Animate(enterExit("slide-in", "pad-out", ui.Transition{Pose: true})), s.Enter(s.TranslatePercent(0, 100)), s.Exit(s.TranslatePercent(0, 100)))
		closePad := func() { a.recurring.pad.Set(false) }
		a.dragToDismiss(panel, closePad)
		a.rounded(panel, surface, sheetRadius, sheetRadius, 0, 0).Children(func() {
			ui.Row().Key("pad-grabber").Style(s.Width(s.Fill), s.Height(20), s.Justify(s.Center), s.Align(s.Center)).
				Role(ui.RoleButton).Label("收起計算機").Focusable().OnClick(closePad).Children(func() {
				a.roundedBox(ui.Row().Style(s.Width(36), s.Height(5)), func(r roles) s.Color { return r.TextMuted }, nil, capsule)
			})
			a.calculator(func() *screen.Calculator { return f.Amount }, f.Amount.Press, func() bool { return true }, closePad, nil)
		})
	})
	ui.Show(func() bool { return !a.recurring.pad.Get() }, func() {
		ui.Column().Key("recurring-save").Style(s.Width(s.Fill), s.Gap(8), s.Padding(bottomPad(8, 0))).Children(func() {
			formChangeOf(f.Change)
			label := "新增"
			if f.Editing() {
				label = "儲存"
			}
			ui.Row().Style(s.Width(s.Fill)).Children(func() {
				a.pillOf(label, pillPrimary, false, func() bool { return !f.CanSave() }, a.saveRecurring)
			})
		})
	})
}

func (a *app) iconPill(pill ui.Element, icon *ui.SVG, danger bool) {
	pill.Style(s.Gap(8)).Children(func() {
		ui.Icon(icon).Key("icon").Style(s.FontSize(20), s.Order(-1), s.TextColor(a.color(func(r roles) s.Color {
			if danger {
				return r.Danger
			}
			return r.Text
		})))
	})
}

func formLabel(text string) {
	ui.Text(text).Style(s.Padding(0, 16), s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
}

type contentRow struct {
	key, label string
	value      func() string
	blank      func() bool
	icon       func() *ui.SVG
	iconColor  func() s.Color
	ring       func() bool
	open       func()
}

func (a *app) recurringContent(f *screen.RecurringForm) {
	formLabel("內容")
	muted := a.color(func(r roles) s.Color { return r.TextMuted })
	fixed := func(icon *ui.SVG) func() *ui.SVG { return func() *ui.SVG { return icon } }
	never := func() bool { return false }
	openPick := func(p recurringPick) func() { return func() { a.recurring.pad.Set(false); a.recurring.pick.Set(p) } }
	sub := contentRow{key: "rule-subcategory", label: "子類別", value: f.SubcategoryText, blank: never,
		icon:      func() *ui.SVG { icon, _ := f.SubcategoryLook(); return categoryIcon(icon) },
		iconColor: a.swatchOf(func() int { _, sw := f.SubcategoryLook(); return sw }), open: openPick(pickSubcategory)}
	account := contentRow{key: "rule-account", label: "帳戶", value: f.AccountText, blank: never, icon: fixed(walletIcon), iconColor: muted, open: openPick(pickAccount)}
	from := contentRow{key: "rule-from", label: "轉出", value: f.AccountText, blank: never, icon: fixed(bankIcon), iconColor: muted, open: openPick(pickAccount)}
	to := contentRow{key: "rule-to", label: "轉入", value: f.ToAccountText, blank: never, icon: fixed(bankIcon), iconColor: muted, open: openPick(pickToAccount)}
	merchant := contentRow{key: "rule-merchant", label: "店家", value: f.MerchantText, blank: func() bool { return f.Merchant.Get() == "" },
		icon: fixed(storeIcon), iconColor: muted, open: openPick(pickMerchant)}
	item := contentRow{key: "rule-item", label: "品項", value: f.ItemText, blank: f.ItemBlank, icon: fixed(listIcon), iconColor: muted,
		open: func() {
			a.recurring.pad.Set(false)
			a.recurring.itemDraft.Set(f.Item.Peek())
			a.recurring.itemOpen.Set(true)
		}}
	amount := contentRow{key: "rule-amount", label: "金額", value: f.AmountText, blank: f.Amount.Blank, icon: fixed(coinIcon), iconColor: muted,
		ring: a.recurring.pad.Get, open: func() { a.recurring.pad.Set(true) }}
	a.card("recurring-content", func() {
		slideSwap("kind-rows", a.recurring.kindDir, f.Kind.Get, func(k rules.Kind) {
			rows := []contentRow{sub, account, merchant, item, amount}
			if k == rules.KindTransfer {
				rows = []contentRow{from, to, item, amount}
			}
			for i, r := range rows {
				a.contentLine(r, i < len(rows)-1)
			}
		})
	})
}

func (a *app) contentLine(r contentRow, line bool) {
	ui.Row().Key(r.key).Style(s.Width(s.Fill), s.Height(formRow), s.Padding(0, 12, 0, 16), s.Gap(12), s.Align(s.Center), s.Position(s.Relative),
		s.Pressed(s.Opacity(0.6))).Role(ui.RoleButton).Label(func() string { return r.label + " " + r.value() }).Focusable().OnClick(r.open).Children(func() {
		ui.Icon(r.icon).Style(s.FontSize(24), s.TextColor(r.iconColor), s.NoShrink(true))
		ui.Text(r.label).Style(s.Width(formLabelW), s.FontSize(15), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Justify(s.End)).Children(func() {
			box := ui.Row().Key("value").Style(s.Shrink(1), s.MinWidth(0), s.Padding(4, 8))
			a.roundedBox(box, func(roles) s.Color { return s.Transparent }, func() ringKind {
				if r.ring != nil && r.ring() {
					return ringAccent
				}
				return ringNone
			}, inputRadius).Children(func() {
				ui.Text(r.value).Style(s.FontSize(17), s.SingleLine(true), s.TextColor(a.color(func(rl roles) s.Color {
					if r.blank() {
						return rl.TextMuted
					}
					return rl.Text
				})))
			})
		})
		ui.Icon(nextIcon).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		if line {
			hairline(iconLine)
		}
	})
}

func (a *app) countStepper(key, lead string, height, valueWidth float32, text func() string, down, up string, atMin func() bool, step func(int)) {
	ui.Row().Key(key).Style(s.Width(s.Fill), s.Height(height), s.Align(s.Center), s.Padding(0, 0, 0, 8)).Children(func() {
		ui.Text(lead).Style(s.Grow(1), s.FontSize(17))
		a.stepButton(down, "−", atMin, func() { step(-1) })
		ui.Text(text).Style(s.Width(valueWidth), s.TextAlign(s.Center), s.FontSize(17), s.SingleLine(true)).Role(ui.RoleStatus)
		a.stepButton(up, "+", func() bool { return false }, func() { step(1) })
	})
}

func (a *app) stepButton(label, sign string, off func() bool, act func()) {
	ui.Row().Key(label).Style(s.Width(tapTarget), s.Height(tapTarget), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true),
		s.Pressed(s.Opacity(0.5)), s.Disabled(s.Opacity(0.4))).Role(ui.RoleButton).Label(label).Disabled(off).Focusable().OnClick(func() {
		if !off() {
			act()
		}
	}).Children(func() {
		a.roundedBox(ui.Row().Style(s.Width(32), s.Height(32), s.Justify(s.Center), s.Align(s.Center)), raised, nil, circle).Children(func() {
			ui.Text(sign).Style(s.FontSize(17), s.FontWeight(s.Semibold))
		})
	})
}

func (a *app) recurringPeriod(f *screen.RecurringForm) {
	formLabel("週期")
	var segs []segment
	for _, p := range recurringFreqs {
		segs = append(segs, segment{key: string(p.freq), label: p.label,
			on: func() bool { return f.Freq.Get() == p.freq }, pick: func() {
				a.recurring.freqDir.Set(direction(freqIndex(f.Freq.Peek()), freqIndex(p.freq)))
				f.Freq.Set(p.freq)
			}})
	}
	a.segmented("週期", thirdWidth, segs)
	a.rounded(ui.Column().Key("period-card").Style(s.Width(s.Fill), s.Padding(4, 8, 8), s.Gap(4)), surface, cardRadius).Children(func() {
		a.countStepper("interval", "間隔", tapTarget, 88, f.IntervalText, "減 1", "加 1", func() bool { return f.Interval.Get() <= 1 }, f.StepInterval)
		slideSwap("freq-days", a.recurring.freqDir, f.Freq.Get, func(freq rules.RecurringFreq) {
			switch freq {
			case rules.FreqWeekly:
				ui.Box().Key("weekdays").Style(s.Width(s.Fill), s.Columns(s.Repeat(7, s.Fr(1))), s.JustifyItems(s.Center)).Role(ui.RoleGroup).Label("星期幾").Children(func() {
					for d := 1; d <= 7; d++ {
						a.dayToggle("星期"+weekdayName(d), weekdayName(d), func() bool { return f.WeekdayOn(d) }, func() { f.ToggleWeekday(d) }, true)
					}
				})
			case rules.FreqMonthly:
				ui.Box().Key("month-days").Style(s.Width(s.Fill), s.Columns(s.Repeat(7, s.Fr(1))), s.JustifyItems(s.Center)).Role(ui.RoleGroup).Label("幾號").Children(func() {
					for d := 1; d <= recurringDay; d++ {
						a.dayToggle(strconv.Itoa(d)+" 號", strconv.Itoa(d), func() bool { return f.MonthDayOn(d) }, func() { f.ToggleMonthDay(d) }, false)
					}
				})
			default:
				a.rounded(ui.Row().Key("year-date").Style(s.Width(s.Fill), s.Height(48), s.Align(s.Center)), raised, capsule).Children(func() {
					a.bareIcon("前一天", previousIcon, 20, nil, func() { f.ShiftYearDate(-1) }).Style(s.Width(48), s.Height(48))
					ui.Text(f.YearDateText).Style(s.Grow(1), s.Basis(0), s.TextAlign(s.Center), s.FontSize(17))
					a.bareIcon("後一天", nextIcon, 20, nil, func() { f.ShiftYearDate(1) }).Style(s.Width(48), s.Height(48))
				})
			}
		})
	})
}

func kindIndex(k rules.Kind) int {
	return slices.IndexFunc(recurringKinds, func(x struct {
		kind  rules.Kind
		label string
	}) bool {
		return x.kind == k
	})
}

func freqIndex(f rules.RecurringFreq) int {
	return slices.IndexFunc(recurringFreqs, func(x struct {
		freq  rules.RecurringFreq
		label string
	}) bool {
		return x.freq == f
	})
}

func slideSwap[T comparable](key string, dir *ui.Signal[float32], value func() T, body func(T)) {
	slide := motion("indicator").animation()
	ui.Column().Key(key).Style(s.Width(s.Fill), s.Position(s.Relative), s.Overflow(s.Clip),
		ui.Animate(&ui.Transition{Animation: slide, Height: true})).
		ChildExit(s.Dynamic(func() s.Attr { return s.TranslatePercent(-100*dir.Get(), 0) })).Children(func() {
		ui.DynamicOn(value, func(v T) {
			from := ui.Untrack(dir.Get)
			ui.Column().Key(fmt.Sprint(key, "-", v)).Style(s.Width(s.Fill),
				ui.Animate(&ui.Transition{Animation: slide, Pose: true}),
				s.Enter(s.TranslatePercent(100*from, 0)), s.Exit(s.TranslatePercent(-100*from, 0))).Children(func() { body(v) })
		})
	})
}

func weekdayName(iso int) string { return weekdayNames[iso%7] }

func (a *app) dayToggle(label, text string, on func() bool, toggle func(), raisedOff bool) {
	ui.Row().Key(label).Style(s.Width(tapTarget), s.Height(tapTarget), s.Justify(s.Center), s.Align(s.Center)).
		Role(ui.RoleButton).Label(label).Checked(on).Focusable().OnClick(func() {
		a.platform.Haptic(HapticSelection)
		toggle()
	}).Children(func() {
		a.roundedBox(ui.Row().Style(s.Width(weekdayDot), s.Height(weekdayDot), s.Justify(s.Center), s.Align(s.Center)), func(r roles) s.Color {
			switch {
			case on():
				return r.Accent
			case raisedOff:
				return r.Raised
			}
			return s.Transparent
		}, nil, circle).Children(func() {
			ui.Text(text).Style(s.FontSize(15), s.TextColor(a.color(func(r roles) s.Color {
				if on() {
					return r.AccentText
				}
				return r.Text
			})), s.Dynamic(func() s.Attr {
				if raisedOff || on() {
					return s.FontWeight(s.Semibold)
				}
				return s.Attr{}
			}), ui.Animate(&ui.Transition{Animation: motion("selection").animation(), Colors: true}))
		})
	})
}

func (a *app) recurringEnd(f *screen.RecurringForm) {
	formLabel("結束")
	var segs []segment
	for _, e := range recurringEnds {
		segs = append(segs, segment{key: string(e.end), label: e.label,
			on: func() bool { return f.EndKind.Get() == e.end }, pick: func() { f.EndKind.Set(e.end) }})
	}
	a.segmented("結束", thirdWidth, segs)
	ui.DynamicOn(f.EndKind.Get, func(end rules.RecurringEndKind) {
		if end == rules.EndNever {
			return
		}
		ui.Column().Key("end-"+string(end)).Style(s.Width(s.Fill), s.Overflow(s.Clip),
			ui.Animate(&ui.Transition{Animation: fieldGrow(), Opacity: true}),
			s.Enter(s.Collapse(true), s.Opacity(0)), s.Exit(s.Collapse(true), s.Opacity(0))).Children(func() {
			if end == rules.EndUntil {
				a.dateFieldUpTo("結束日", f.EndDate, true, false, nil, nil, f.EndProblem)
				return
			}
			a.rounded(ui.Row().Key("count").Style(s.Width(s.Fill), s.Padding(0, 4, 0, 8)), surface, inputRadius).Children(func() {
				a.countStepper("count-stepper", "共", 48, 72, f.CountText, "少 1 次", "多 1 次", func() bool { return f.EndCount.Get() <= f.MinCount() }, f.StepCount)
			})
		})
	})
}

func (a *app) recurringNext(f *screen.RecurringForm) {
	el := ui.Row().Key("next").Style(s.Width(s.Fill), s.MinHeight(formRow), s.Padding(8, 12, 8, 16), s.Gap(12), s.Align(s.Center),
		s.Pressed(s.Opacity(0.6))).Role(ui.RoleButton).Label(func() string { return "下一次 " + f.NextText() + "，看之後的排定日" }).
		Disabled(func() bool { return !f.HasSchedule() }).Focusable().OnClick(func() {
		if f.HasSchedule() {
			a.recurring.pad.Set(false)
			a.recurring.schedule.Set(true)
		}
	})
	a.rounded(el, surface, cardRadius).Children(func() {
		ui.Text("下一次").Style(s.FontSize(17), s.NoShrink(true))
		ui.Text(f.NextText).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextAlign(s.End), s.FontSize(17), s.SingleLine(true), s.TextColor(a.color(func(r roles) s.Color {
			if f.HasSchedule() {
				return r.Text
			}
			return r.TextMuted
		})))
		ui.Icon(nextIcon).Style(s.FontSize(16), s.NoShrink(true), s.TextColor(a.color(func(r roles) s.Color {
			if f.HasSchedule() {
				return r.TextMuted
			}
			return s.Transparent
		})))
	})
}

func (a *app) recurringPicker(f *screen.RecurringForm) {
	pick := a.recurring.pick
	closePick := func() { pick.Set(pickNone) }
	title := func() string {
		switch pick.Get() {
		case pickSubcategory:
			return "選擇子類別"
		case pickMerchant:
			return "選擇店家"
		}
		return "選擇帳戶"
	}
	a.pushPageOf("recurring-pick", title, closePick, nil, func() {
		a.statsPageScroll("pick-scroll", func() {
			ui.DynamicOn(pick.Get, func(p recurringPick) {
				switch p {
				case pickSubcategory:
					groups := ui.Untrack(f.SubcategoryGroups)
					if len(groups) == 0 {
						a.emptyState(emptyPage, gridIcon, "沒有可以選的子類別", "子類別都封存了。到「類別和標籤」取消封存或新增子類別。", nil)
					}
					for _, g := range groups {
						ui.Column().Key("group-"+g.Name).Style(s.Width(s.Fill), s.Gap(8), s.Padding(16, pageX, 0)).Children(func() {
							cardTitle(g.Name)
							a.card("pick-"+g.Name, func() {
								for i, c := range g.Choices {
									a.listRow(listItem{key: c.ID, title: c.Name, icon: categoryIcon(c.Icon), iconColor: a.swatch(c.Swatch), height: singleRow,
										line: lineIf(i < len(g.Choices)-1, iconLine), checked: func() bool { return f.Subcategory.Get() == c.ID },
										open: func() { f.ChooseSubcategory(c.ID); closePick() }})
								}
							})
						})
					}
				default:
					choices, current, choose := f.AccountChoices, f.Account.Get, f.ChooseAccount
					switch p {
					case pickToAccount:
						choices, current, choose = f.ToAccountChoices, f.ToAccount.Get, f.ChooseToAccount
					case pickMerchant:
						choices, current, choose = f.MerchantChoices, f.Merchant.Get, f.ChooseMerchant
					}
					list := ui.Untrack(choices)
					if len(list) == 0 {
						a.emptyState(emptyPage, bankIcon, "沒有可以轉入的帳戶", "轉入帳戶要是另 1 個幣別相同、沒有封存的帳戶。", nil)
						return
					}
					ui.Column().Style(s.Width(s.Fill), s.Padding(16, pageX, 0)).Children(func() {
						a.card("pick-list", func() {
							for i, c := range list {
								a.listRow(listItem{key: "c-" + c.ID, title: c.Name, height: singleRow, line: lineIf(i < len(list)-1, textLine),
									checked: func() bool { return current() == c.ID }, open: func() { choose(c.ID); closePick() }})
							}
						})
					})
				}
			})
		})
	})
}

func lineIf(more bool, inset float32) float32 {
	if more {
		return inset
	}
	return 0
}

func (a *app) recurringSchedule(f *screen.RecurringForm) {
	a.pushPage("recurring-schedule", "排定日", func() { a.recurring.schedule.Set(false) }, nil, func() {
		a.statsPageScroll("schedule-scroll", func() {
			ui.DynamicOn(func() string { return scheduleKey(f.Schedule(), a.state.Today()) }, func(string) {
				today := ui.Untrack(a.state.Today)
				ui.Column().Style(s.Width(s.Fill), s.Padding(0, pageX)).Children(func() {
					for _, m := range ui.Untrack(f.Schedule) {
						on := map[string]bool{}
						for _, d := range m.Dates {
							on[d] = true
						}
						a.rounded(ui.Column().Key("sched-"+m.Month).Style(s.Width(s.Fill), s.Margin(16, 0, 0), s.Padding(12, 8, 8), s.Gap(4)).
							Role(ui.RoleGroup).Label(m.Title), surface, cardRadius).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Height(32), s.Padding(0, 8), s.Align(s.Center)).Children(func() {
								ui.Text(m.Title).Style(s.Grow(1), s.FontSize(17), s.FontWeight(s.Semibold))
								ui.Text(m.Count).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
							})
							days := s.Columns(s.Repeat(7, s.Fr(1)))
							ui.Box().Style(s.Width(s.Fill), days).Children(func() {
								for _, name := range weekdayNames {
									ui.Text(name).Style(s.TextAlign(s.Center), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
								}
							})
							ui.Box().Style(s.Width(s.Fill), days, s.AutoRows(s.Tracks(s.Fixed(tapTarget))), s.JustifyItems(s.Center), s.Align(s.Center)).Children(func() {
								for w, week := range screen.MonthWeeks(m.Month) {
									for i, date := range week {
										if date == "" {
											ui.Row().Key("blank-" + strconv.Itoa(w) + "-" + strconv.Itoa(i))
											continue
										}
										label := dayName(date)
										if on[date] {
											label += "，排定日"
										}
										a.scheduleDot(date, today, on[date]).Label(label)
									}
								}
							})
						})
					}
				})
			})
		})
	})
}

func fieldGrow() ui.Animation {
	row := motion("row-collapse")
	return ui.Animation{Duration: row.duration, Ease: row.ease()}
}

func scheduleKey(months []screen.ScheduleMonth, today string) string {
	var b strings.Builder
	b.WriteString(today)
	for _, m := range months {
		b.WriteString("|")
		b.WriteString(strings.Join(m.Dates, ","))
	}
	return b.String()
}

func (a *app) scheduleDot(date, todayDate string, on bool) ui.Element {
	dot := ui.Row().Key(date).Style(s.Width(monthDay), s.Height(monthDay), s.Justify(s.Center), s.Align(s.Center)).Role(ui.RoleImage)
	return a.roundedBox(dot, func(r roles) s.Color {
		if on {
			return r.Accent
		}
		return s.Transparent
	}, nil, circle).Children(func() {
		today := todayDate == date
		attrs := []s.Attr{s.FontSize(17), s.TextColor(a.color(func(r roles) s.Color {
			switch {
			case on:
				return r.AccentText
			case today:
				return r.Accent
			}
			return r.TextMuted
		}))}
		if on || today {
			attrs = append(attrs, s.FontWeight(s.Semibold))
		}
		ui.Text(strings.TrimPrefix(date[8:], "0")).Style(attrs...)
	})
}

func (a *app) recurringDialogs(f *screen.RecurringForm) {
	a.askDialog(a.recurring.askingPast, func() string { return "將產生 " + strconv.Itoa(f.PastCount()) + " 筆交易，要儲存嗎？" },
		"排定日已經過了的交易，儲存後立即記上。", "儲存", false, func() {
			a.recurring.askingPast.Set(false)
			a.sendRecurring()
		})
	a.askDialog(a.recurring.askingStop, func() string { return "停止「" + f.Name() + "」？" },
		"已產生的交易會保留。", "停止", true, func() {
			a.recurring.askingStop.Set(false)
			a.platform.Haptic(HapticWarning)
			a.sendSaved("已停止「" + ui.Untrack(f.Name) + "」")(a.state.RecurringStop())
		})
	ui.Dialog(a.recurring.itemOpen, func(panel ui.Element) {
		a.dialogPanel(panel, dialogWidth)
		dialogTitle("品項")
		done := func() {
			f.Item.Set(a.recurring.itemDraft.Peek())
			a.recurring.itemOpen.Set(false)
		}
		a.field(a.recurring.itemDraft, fieldSpec{label: "品項", placeholder: "例如：房租", panel: true}).ReturnKey(ui.ReturnDone).OnSubmit(done).AutoFocus()
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			a.pill("取消", false, false, nil, func() { a.recurring.itemOpen.Set(false) })
			a.pill("完成", true, false, nil, done)
		})
	})
}

func (a *app) askDialog(open *ui.Signal[bool], question func() string, detail, act string, danger bool, onAct func()) {
	ui.Dialog(open, func(panel ui.Element) {
		a.dialogPanel(panel, dialogWidth)
		ui.Text(question).Style(s.FontSize(17), s.FontWeight(s.Semibold))
		if detail != "" {
			ui.Text(detail).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Margin(4, 0, 0)).Children(func() {
			a.pill("取消", false, false, nil, func() { open.Set(false) })
			a.pill(act, !danger, danger, nil, onAct)
		})
	})
}

func (a *app) saveRecurring() {
	f := a.state.RecurringState.RecurringForm.Peek()
	if f == nil || !ui.Untrack(f.CanSave) {
		return
	}
	if ui.Untrack(f.PastCount) > 0 {
		a.recurring.askingPast.Set(true)
		return
	}
	a.sendRecurring()
}

func (a *app) sendRecurring() {
	f := a.state.RecurringState.RecurringForm.Peek()
	if f == nil {
		return
	}
	a.sendSaved(ui.Untrack(f.SaveToast))(a.state.RecurringSave(a.clock()))
}

func (a *app) resumeRecurring() {
	f := a.state.RecurringState.RecurringForm.Peek()
	if f == nil {
		return
	}
	a.sendSaved("已重新開始「" + ui.Untrack(f.Name) + "」")(a.state.RecurringResume())
}
