package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	topBarHeight   = 52
	tapTarget      = 44
	pageX          = 16
	floatOffset    = 24
	floatClearance = 102
	capsuleWidth   = 370
	capsuleHeight  = 62
	sheetRadius    = 36
	dialogRadius   = 28
	cardRadius     = 20
	capsule        = 999
	circle         = capsule
	monthDay       = 40
)

func surface(r roles) s.Color { return r.Surface }
func accent(r roles) s.Color  { return r.Accent }

func topBar(title string, back func(), trailing func()) {
	ui.Row().Key("top-bar").Style(s.Width(s.Fill), s.Height(topBarHeight), s.Align(s.Center), s.Padding(0, 4), s.NoShrink(true)).Children(func() {
		ui.Row().Style(s.Width(tapTarget*2), s.Height(tapTarget), s.Align(s.Center)).Children(func() {
			if back != nil {
				iconButton("返回", previousIcon).OnClick(back)
			}
		})
		ui.Text(title).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextAlign(s.Center), s.FontSize(17), s.FontWeight(s.Semibold), s.SingleLine(true))
		ui.Row().Style(s.Width(tapTarget*2), s.Height(tapTarget), s.Align(s.Center), s.Justify(s.End)).Children(func() {
			if trailing != nil {
				trailing()
			}
		})
	})
}

func (a *app) bannerShown() bool {
	return a.state.SyncBanner().Text != ""
}

type tabItem struct {
	key   string
	tab   screen.Tab
	label string
	icon  *ui.SVG
}

var tabs = []tabItem{
	{"tab-home", screen.TabHome, "首頁", homeIcon},
	{"tab-stats", screen.TabStats, "統計", statsIcon},
	{"tab-entry", screen.TabEntry, "記一筆", addIcon},
	{"tab-accounts", screen.TabAccounts, "帳戶", walletIcon},
	{"tab-settings", screen.TabSettings, "設定", settingsIcon},
}

const (
	capsuleMiniSize = 60
	materialBlur    = 20
)

func materialTint(r roles) s.Color { return r.Surface.Alpha(0.72) }

func (a *app) tabCapsule() {
	c := ui.Current()
	mini := func() bool {
		tab := a.state.Tab.Get()
		return a.shell.capsuleMini.Get() && (tab == screen.TabHome || tab == screen.TabStats || tab == screen.TabAccounts)
	}
	t := ui.AnimateTo(func() float32 {
		if mini() {
			return 1
		}
		return 0
	}, motion("capsule-shrink").animation())
	lerp := func(from, to float32) float32 { return from + (to-from)*t.Get() }
	width := func() float32 { return lerp(capsuleWidth, capsuleMiniSize) }
	height := func() float32 { return lerp(capsuleHeight, capsuleMiniSize) }
	ui.Box().Key("tab-capsule").Style(
		s.Position(s.Absolute), s.Bottom(floatOffset),
		s.Left(func() s.Length { return s.Px((c.Size().Get().Width - width()) / 2) }),
		s.Width(func() s.Length { return s.Px(width()) }),
		s.Height(func() s.Length { return s.Px(height()) }),
		s.Radius(capsule), s.Overflow(s.Clip),
	).Role(ui.RoleTabList).Label("分頁").Material(glass.Blur{Radius: materialBlur}).Children(func() {
		fill := func(key string, color func(roles) s.Color, opacity func() float32) {
			ui.Row().Key(key).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
				s.Background(a.color(color)), ui.LiveOpacity(opacity))
		}
		fill("capsule-tint", materialTint, func() float32 { return 1 - t.Get() })
		fill("capsule-accent", accent, t.Get)
		ui.Row().Key("tab-row").Style(s.Position(s.Absolute), s.Width(capsuleWidth-8), s.Height(capsuleHeight-8),
			s.Left(func() s.Length { return s.Px((width()-capsuleWidth)/2 + 4) }),
			s.Top(func() s.Length { return s.Px((height()-capsuleHeight)/2 + 4) }),
			s.Align(s.Center), ui.LiveOpacity(func() float32 { return 1 - t.Get() })).Children(func() {
			a.tabIndicator()
			for _, it := range tabs {
				if it.tab == screen.TabEntry {
					ui.Row().Style(s.Width(tabEntryWidth), s.Height(s.Fill), s.NoShrink(true))
					continue
				}
				a.tabButton(it, mini)
			}
		})
		entry := tabs[slices.IndexFunc(tabs, func(it tabItem) bool { return it.tab == screen.TabEntry })]
		plusW := func() float32 { return lerp(56, capsuleMiniSize) }
		plusH := func() float32 { return lerp(tapTarget, capsuleMiniSize) }
		a.rounded(ui.Column().Key(entry.key).Style(s.Position(s.Absolute),
			s.Left(func() s.Length { return s.Px((width() - plusW()) / 2) }),
			s.Top(func() s.Length { return s.Px((height() - plusH()) / 2) }),
			s.Width(func() s.Length { return s.Px(plusW()) }),
			s.Height(func() s.Length { return s.Px(plusH()) }),
			s.Justify(s.Center), s.Align(s.Center)).
			Role(ui.RoleButton).Label(entry.label).Focusable().OnClick(func() {
			a.shell.capsuleMini.Set(false)
			a.state.OpenEntry(a.today())
		}), accent, capsule).Children(func() {
			ui.Icon(entry.icon).Style(s.FontSize(26), s.TextColor(a.color(func(r roles) s.Color { return r.AccentText })))
		})
	})
}

const tabEntryWidth = 56 + 2*4

func (a *app) tabIndicator() {
	index := func() int {
		cur := a.state.Tab.Get()
		n := 0
		for _, it := range tabs {
			if it.tab == screen.TabEntry {
				continue
			}
			if it.tab == cur {
				return n
			}
			n++
		}
		return 0
	}
	slot := float32(capsuleWidth-8-tabEntryWidth) / 4
	ui.Row().Key("tab-indicator").Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Width(slot),
		s.Left(func() s.Length {
			i := index()
			x := float32(i) * slot
			if i >= 2 {
				x += tabEntryWidth
			}
			return s.Px(x)
		}),
		ui.Animate(&ui.Transition{Animation: motion("indicator").animation(), Position: true})).Children(func() {
		a.stretched(index, raised, capsule)
	})
}

func (a *app) tabButton(it tabItem, mini func() bool) {
	on := func() bool {
		return a.state.Tab.Get() == it.tab
	}
	color := a.color(func(r roles) s.Color {
		if on() {
			return r.Accent
		}
		return r.TextMuted
	})
	ui.Row().Key(it.key+"-slot").Style(s.Grow(1), s.Basis(0), s.Height(s.Fill)).Children(func() {
		ui.Show(func() bool { return !mini() }, func() {
			ui.Column().Key(it.key).Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.Center), s.Align(s.Center), s.Gap(2),
				ui.Animate(&ui.Transition{Animation: motion("capsule-shrink").animation(), Opacity: true}), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0))).
				Role(ui.RoleTab).Label(func() string {
				if it.tab == screen.TabSettings && a.state.SyncAlert() != screen.AlertNone {
					return it.label + "，同步需要處理"
				}
				return it.label
			}).Checked(on).Focusable().OnClick(func() {
				a.openTab(it.tab)
			}).Children(func() {
				ui.Box().Style(s.Position(s.Relative)).Children(func() {
					ui.Icon(it.icon).Style(s.FontSize(24), s.TextColor(color))
					if it.tab == screen.TabSettings {
						ui.Show(func() bool { return a.state.SyncAlert() != screen.AlertNone }, func() {
							a.rounded(ui.Row().Key("alert-dot").Style(s.Position(s.Absolute), s.Top(0), s.Right(-2), s.Width(alertDot), s.Height(alertDot)), danger, circle)
						})
					}
				})
				ui.Text(it.label).Style(s.FontSize(10), s.FontWeight(s.Medium), s.TextColor(color))
			})
		})
	})
}

func (a *app) openTab(tab screen.Tab) {
	a.shell.capsuleMini.Set(false)
	cur := a.state.Tab.Peek()
	if tab == cur {
		return
	}
	at := func(t screen.Tab) int {
		return slices.IndexFunc(tabs, func(it tabItem) bool { return it.tab == t })
	}
	a.shell.tabPager.push(tabKey(tab), direction(at(cur), at(tab)))
	a.state.Open(tab)
}

type floatingAction struct {
	label string
	icon  *ui.SVG
	do    func()
}

func (a *app) floatingActions(actions ...floatingAction) {
	a.shrinkingActions(nil, actions...)
}

func (a *app) shrinkingActions(compact func() bool, actions ...floatingAction) {
	if compact == nil {
		compact = func() bool { return false }
	}
	ui.Row().Key("floating-actions").Style(
		s.Position(s.Absolute), s.Left(0), s.Right(0), s.Justify(s.Center), s.Gap(12),
		s.Bottom(floatOffset),
	).Children(func() {
		for _, act := range actions[:min(len(actions), 2)] {
			a.rounded(ui.Row().Key(act.label).Style(s.Height(50), s.Align(s.Center),
				s.Padding(func() s.Edges {
					if compact() {
						return s.Pad(0, 15)
					}
					return s.Pad(0, 20)
				}),
				ui.Animate(&ui.Transition{Animation: motion("capsule-shrink").animation(), Size: true})).
				Role(ui.RoleButton).Label(act.label).Focusable().OnClick(act.do), surface, capsule).Children(func() {
				ui.Icon(act.icon).Style(s.FontSize(20), s.TextColor(a.color(accent)))
				ui.Show(func() bool { return !compact() }, func() {
					ui.Text(act.label).Style(s.FontSize(17), s.FontWeight(s.Semibold), s.Margin(0, 0, 0, 8), s.SingleLine(true),
						ui.Animate(enterExit("selection", "selection", ui.Transition{Opacity: true})), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)))
				})
			})
		}
	})
}

func (a *app) confirmDialog(open *ui.Signal[bool], question, detail, keep, act string, onKeep, onAct func()) {
	ui.Dialog(open, func(panel ui.Element) {
		a.dialogPanel(panel, dialogWidth)
		dialogTitle(question)
		if detail != "" {
			ui.Text(detail).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Margin(4, 0, 0)).Children(func() {
			a.pill(keep, false, false, nil, onKeep)
			a.pill(act, false, true, nil, onAct)
		})
	})
}

const wheelRow = 44

func (a *app) wheelList(index *ui.Signal[int], choices []screen.Choice) {
	last := float32(len(choices) - 1)
	at := func(i int) ui.Point { return ui.Point{Y: -float32(i) * wheelRow} }
	offset := ui.NewSignal(at(index.Peek()))
	shown := ui.NewSignal(offset.Peek())
	nearest := func(p ui.Point) int { return int(min(max(-p.Y/wheelRow+0.5, 0), last+0.5)) }
	pressY := float32(0)
	ui.Box().Key("wheel-frame").Style(s.Width(s.Fill), s.Height(5*wheelRow), s.Position(s.Relative), s.Overflow(s.Clip)).Children(func() {
		a.roundedBox(ui.Row().Key("wheel-middle").Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(2*wheelRow), s.Height(wheelRow)),
			raised, nil, capsule)
		ui.Column().Key("wheel").Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(2*wheelRow)).
			Draggable(offset, ui.DraggableOptions{
				Axis:   s.Vertical,
				Bounds: &ui.Rect{Y: -last * wheelRow, H: last * wheelRow},
				Snap:   func(p ui.Point) ui.Point { return at(nearest(p)) },
				Shown:  shown,
				OnSettle: func(p ui.Point) {
					if i := nearest(p); index.Peek() != i {
						index.Set(i)
					}
				},
			}).OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				pressY = ev.Window.Y
			case ui.PointerRelease:
				if abs32(ev.Window.Y-pressY) < 6 {
					i := int(min(max(ev.Y/wheelRow, 0), last))
					index.Set(i)
					offset.Set(at(i))
				}
			}
		}).Children(func() {
			for i, c := range choices {
				ui.Row().Key(c.ID).Style(
					s.Width(s.Fill), s.Height(wheelRow), s.Justify(s.Center), s.Align(s.Center), s.Gap(8),
					s.Opacity(func() float32 {
						return 1 - 0.55*min(abs32(-shown.Get().Y/wheelRow-float32(i)), 1)
					}),
				).Role(ui.RoleOption).Label(c.Name).Checked(func() bool { return index.Get() == i }).Children(func() {
					ui.Text(c.ID).Style(s.Width(44), s.FontSize(17), s.FontWeight(s.Semibold))
					ui.Text(screen.CurrencyName(c.ID)).Style(s.Width(64), s.FontSize(17))
				})
			}
		})
	})
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func dayName(date string) string {
	d, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}
	return fmt.Sprintf("%d 月 %d 日", d.Month(), d.Day())
}

var weekdayNames = [7]string{"日", "一", "二", "三", "四", "五", "六"}

type dayCell struct {
	row, size float32
	width     func() float32
	note      func(date string) screen.Money
	off       func(date string) bool
}

func (a *app) monthGrid(month string, picked, today func() string, pick func(date string), cells ...dayCell) {
	cell := dayCell{row: tapTarget, size: monthDay}
	if len(cells) > 0 {
		cell = cells[0]
	}
	weeks := screen.MonthWeeks(month)
	pickedMemo := ui.NewMemo(picked)
	sel := ui.NewSelector(pickedMemo)
	days := s.Columns(s.Repeat(7, s.Fr(1)))
	ui.Column().Key("month-"+month).Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), days).Children(func() {
			for _, name := range weekdayNames {
				ui.Text(name).Style(s.TextAlign(s.Center), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			}
		})
		align := s.Align(s.Center)
		if cell.note != nil {
			align = s.Align(s.Start)
		}
		ui.Box().Style(s.Width(s.Fill), days, s.AutoRows(s.Tracks(s.Fixed(cell.row))), s.JustifyItems(s.Center), align, s.Position(s.Relative)).Children(func() {
			if cell.width != nil {
				a.dayIndicator(weeks, cell, pickedMemo.Get)
			}
			shown := weeks[:]
			if cell.note != nil {
				shown = datedWeeks(weeks)
			}
			for w, week := range shown {
				for i, date := range week {
					if date == "" {
						ui.Row().Key(fmt.Sprint("blank-", w, "-", i))
						continue
					}
					on := func() bool { return sel.Is(date) }
					if cell.note == nil {
						a.dayDot(cell, date, on, today).Role(ui.RoleButton).Label(dayName(date)).Checked(on).Focusable().OnClick(func() { pick(date) })
						continue
					}
					off := func() bool { return cell.off != nil && cell.off(date) }
					net := func() screen.Money { return cell.note(date) }
					label := func() string {
						text := dayName(date)
						if m := net(); m.Text != "" {
							text += "，" + m.Text
						}
						return text
					}
					ui.Column().Key("cell-"+date).Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Gap(4), s.Padding(4, 0, 0),
						s.Dynamic(func() s.Attr {
							if off() {
								return s.Opacity(0.4)
							}
							return s.Attr{}
						})).
						Role(ui.RoleButton).Label(label).Checked(on).Disabled(off).Focusable().OnClick(func() {
						if !ui.Untrack(off) {
							pick(date)
						}
					}).Children(func() {
						a.dayDot(cell, date, on, today)
						a.moneyOf(net, 11)
					})
				}
			}
		})
	})
}

func (a *app) dayIndicator(weeks [6][7]string, cell dayCell, picked func() string) {
	at := func() (int, int, bool) {
		p := picked()
		for w, week := range weeks {
			for i, date := range week {
				if date != "" && date == p {
					return w, i, true
				}
			}
		}
		return 0, 0, false
	}
	ui.Row().Key("day-indicator").Style(s.Position(s.Absolute), s.Width(cell.size), s.Height(cell.size),
		s.Left(func() s.Length {
			_, col, _ := at()
			w := cell.width() / 7
			return s.Px(float32(col)*w + (w-cell.size)/2)
		}),
		s.Top(func() s.Length {
			row, _, _ := at()
			return s.Px(float32(row)*cell.row + 4)
		}),
		s.Opacity(func() float32 {
			if _, _, ok := at(); ok {
				return 1
			}
			return 0
		}),
		ui.Animate(&ui.Transition{Animation: motion("indicator").animation(), Position: true, Opacity: true})).Children(func() {
		a.stretched(func() int {
			row, col, _ := at()
			return row*7 + col
		}, accent, circle)
	})
}

func (a *app) dayDot(cell dayCell, date string, on func() bool, today func() string) ui.Element {
	dot := ui.Row().Key(date).Style(s.Width(cell.size), s.Height(cell.size), s.Justify(s.Center), s.Align(s.Center))
	return a.roundedBox(dot, func(r roles) s.Color {
		if on() && cell.width == nil {
			return r.Accent
		}
		return s.Transparent
	}, nil, circle).Children(func() {
		ui.Text(strings.TrimPrefix(date[8:], "0")).Style(s.FontSize(17), s.TextColor(a.color(func(r roles) s.Color {
			switch {
			case on():
				return r.AccentText
			case today() == date:
				return r.Accent
			}
			return r.Text
		})), s.Dynamic(func() s.Attr {
			if on() || today() == date {
				return s.FontWeight(s.Semibold)
			}
			return s.Attr{}
		}), ui.Animate(&ui.Transition{Animation: motion("selection").animation(), Colors: true}))
	})
}

type emptySize int

const (
	emptyPage emptySize = iota
	emptyRow
)

type emptyAction struct {
	label     string
	icon      *ui.SVG
	secondary bool
	busy      func() bool
	do        func()
}

func (a *app) emptyState(size emptySize, icon *ui.SVG, title, description string, action *emptyAction) {
	picture, pad := float32(48), float32(32)
	if size == emptyRow {
		picture, pad = 32, 16
	}
	ui.Column().Key("empty-"+title).Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(pad, pageX),
		ui.Animate(enterExit("empty-enter", "empty-exit", ui.Transition{Opacity: true, Pose: true})),
		s.Enter(s.Opacity(0), s.Y(6)), s.Exit(s.Opacity(0))).Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.FontSize(picture), s.TextColor(a.color(func(r roles) s.Color { return r.Quiet })))
		}
		ui.Text(title).Style(s.FontSize(17), s.FontWeight(s.Semibold), s.TextAlign(s.Center))
		if description != "" {
			ui.Text(description).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
		}
		if action != nil {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center)).Children(func() {
				kind := pillPrimary
				if action.secondary {
					kind = pillPage
				}
				pill := a.pillOf(action.label, kind, false, action.busy, action.do).Key("empty-action-"+action.label).Style(s.Grow(0), s.Basis(s.Auto), s.Gap(8))
				if action.icon != nil {
					spin := spinWhile(action.busy)
					pill.Children(func() {
						ui.Icon(action.icon).Key("icon").Style(s.FontSize(20), s.Order(-1), s.Rotate(spin))
					})
				}
			})
		}
	})
}

func (a *app) toastHost() {
	c := ui.Current()
	safe := c.SafeArea()
	var cancel func()
	ui.Watch(a.shell.toast.Get, func(note, _ toastNote) {
		if cancel != nil {
			cancel()
			cancel = nil
		}
		if note.text != "" {
			c.Announce(note.text)
			cancel = c.After(toastShown, func() { a.shell.toast.Set(toastNote{}) })
		}
	})
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	ui.Show(func() bool { return a.shell.toast.Get().text != "" }, func() {
		ui.Overlay(func() {
			ui.Row().Key("toast-place").Style(
				s.Position(s.Absolute), s.Top(func() s.Length { return s.Px(safe.Get().Top + topBarHeight + 8) }),
				s.Left(0), s.Right(0), s.Justify(s.Center),
				ui.Animate(enterExit("toast-enter", "toast-exit", ui.Transition{Opacity: true, Pose: true})),
				s.Enter(s.Opacity(0), s.Y(-12)), s.Exit(s.Opacity(0), s.Y(-12)),
			).Children(func() {
				a.rounded(ui.Row().Key("toast").Style(s.Height(tapTarget), s.Padding(0, 16), s.Gap(8), s.Align(s.Center), s.Justify(s.Center)),
					surface, capsule).Children(func() {
					ui.Icon(func() *ui.SVG {
						if a.shell.toast.Get().failed {
							return warningIcon
						}
						return checkIcon
					}).Style(s.FontSize(18), s.TextColor(a.color(func(r roles) s.Color {
						if a.shell.toast.Get().failed {
							return r.Danger
						}
						return r.Accent
					})))
					ui.Text(func() string { return a.shell.toast.Get().text }).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.SingleLine(true), s.Shrink(1))
				})
			})
		})
	})
}

func spinWhile(busy func() bool) func() float32 {
	if busy == nil {
		return func() float32 { return 0 }
	}
	turn := motion("loading")
	angle := ui.NewAnimated(float32(0), ui.Animation{Duration: turn.duration, Ease: turn.ease()})
	more := func() {
		if busy() && angle.Settled() {
			angle.Set(angle.Peek() + 360)
		}
	}
	ui.Watch(busy, func(bool, bool) { more() })
	ui.Watch(angle.Settled, func(bool, bool) { more() })
	return angle.Get
}
