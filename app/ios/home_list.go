package main

import (
	"fmt"
	"time"

	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func calendarHeight(month string) float32 {
	return float32(18 + 4 + len(datedWeeks(screen.MonthWeeks(month)))*calendarRow + 16)
}

func datedWeeks(weeks [6][7]string) [][7]string {
	var out [][7]string
	for _, week := range weeks {
		if week != [7]string{} {
			out = append(out, week)
		}
	}
	return out
}

type cardPart int

const (
	partHead cardPart = iota
	partRow
	partNone
)

type cardItem struct {
	Key        string
	Part       cardPart
	Head       string
	Total      screen.Money
	MutedTotal bool
	Row        screen.HomeRow
	Gap, Last  bool
	Line       float32
	Opened     bool
	Scope      string
}

func dayItems(days []screen.HomeDay, none string) []cardItem {
	var out []cardItem
	for i, d := range days {
		head := cardItem{Key: "head-" + d.Date, Part: partHead, Head: d.Label, Gap: i > 0}
		if d.Total != nil {
			head.Total = *d.Total
		}
		out = append(out, head)
		if len(d.Rows) == 0 && none != "" {
			out = append(out, cardItem{Key: "none-" + d.Date, Part: partNone, Head: none, Last: true})
			continue
		}
		out = append(out, rowItems(d.Rows)...)
		if len(d.Rows) == 0 {
			out[len(out)-1].Last = true
		}
	}
	return out
}

func searchItems(groups []screen.SearchGroup) []cardItem {
	var out []cardItem
	for i, g := range groups {
		out = append(out, cardItem{Key: "head-" + g.Key, Part: partHead, Head: g.Head, Total: screen.Money{Text: g.Total}, MutedTotal: true, Gap: i > 0})
		out = append(out, rowItems(g.Rows)...)
	}
	return out
}

func rowItems(rows []screen.HomeRow) []cardItem {
	out := make([]cardItem, 0, len(rows))
	for i, r := range rows {
		it := cardItem{Key: "row-" + r.Key, Part: partRow, Row: r, Last: i == len(rows)-1}
		if !it.Last {
			it.Line = iconLine
		}
		out = append(out, it)
	}
	return out
}

func (a *app) markOpened(items []cardItem) []cardItem {
	e := a.state.Entry.Get()
	if e == nil || !a.entry.grow {
		return items
	}
	id := e.TxID()
	for i := range items {
		if items[i].Part == partRow && items[i].Row.TxID == id {
			items[i].Opened = true
		}
	}
	return items
}

const lazyRows = 80

func (a *app) scoped(scope string, items func() []cardItem) func() []cardItem {
	gen := fmt.Sprint(scope, "-", a.home.flyGen)
	return func() []cardItem {
		out := a.markOpened(items())
		for i := range out {
			out[i].Scope = gen
		}
		return out
	}
}

func (a *app) cardList(key, scope string, items func() []cardItem) {
	long := false
	scoped := a.scoped(scope, items)
	ui.List(func() []cardItem {
		out := scoped()
		long = len(out) > lazyRows
		return out
	}, func(it cardItem) string { return it.Key }, func(it cardItem, _ ui.ListRow) {
		a.cardPart(it)
	}).MadeWhileShown(func(cardItem) bool { return long }).EstimatedRowHeight(listRow).Key(key).Style(s.Width(s.Fill), s.NoShrink(true))
}

func (a *app) cardPart(it cardItem) {
	top := float32(0)
	if it.Gap {
		top = 16
	}
	switch it.Part {
	case partHead:
		ui.Column().Style(s.Width(s.Fill), s.Padding(top, pageX, 0)).Children(func() {
			radii := []float32{cardRadius, cardRadius, 0, 0}
			if it.Last {
				radii = []float32{cardRadius}
			}
			a.rounded(ui.Row().Key("head").Style(s.Width(s.Fill), s.Height(tapTarget), s.Padding(0, 16), s.Align(s.Center), s.Gap(12), s.Position(s.Relative)), surface, radii...).Children(func() {
				ui.Text(it.Head).Style(s.Grow(1), s.FontSize(17), s.FontWeight(s.Semibold), s.SingleLine(true))
				if it.Total.Text != "" {
					total := it.Total
					if it.MutedTotal {
						ui.Text(total.Text).Style(s.FontSize(17), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true))
					} else {
						a.money(total, 17, s.FontWeight(s.Semibold))
					}
				}
				if !it.Last {
					hairline(16)
				}
			})
		})
	case partNone:
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, pageX)).Children(func() {
			a.rounded(ui.Row().Key("none").Style(s.Width(s.Fill), s.Height(listRow), s.Justify(s.Center), s.Align(s.Center)), surface, 0, 0, cardRadius, cardRadius).Children(func() {
				ui.Text(it.Head).Style(s.FontSize(17), s.TextColor(s.Palette.TextMuted))
			})
		})
	default:
		a.txRow(it)
	}
}

func (a *app) money(m screen.Money, size float32, extra ...s.Attr) {
	a.moneyOf(func() screen.Money { return m }, size, extra...)
}

func (a *app) moneyOf(m func() screen.Money, size float32, extra ...s.Attr) {
	color := a.color(func(r roles) s.Color {
		switch m().Tone {
		case screen.ToneIncome:
			return r.Income
		case screen.ToneExpense:
			return r.Expense
		}
		return r.Text
	})
	ui.Text(func() string { return m().Text }).Style(append([]s.Attr{s.FontSize(size), s.TextColor(color), s.SingleLine(true), s.NoShrink(true)}, extra...)...)
}

type flyKey struct{ scope, tx, part string }

func flyFrom(scope, tx, part string, anim string) s.Attr {
	return ui.Animate(&ui.Transition{Animation: motion(anim).animation(), Match: flyKey{scope, tx, part}, Fly: true})
}

func (a *app) txRow(it cardItem) {
	r := it.Row
	height := float32(listRow)
	if r.Detail == "" && r.HomeNote == "" {
		height = singleRow
	}
	leaving := func() bool {
		id := a.home.leavingTx.Get()
		return id != "" && r.Of == id
	}
	radii := []float32{0}
	if it.Last {
		radii = []float32{0, 0, cardRadius, cardRadius}
	}
	ui.Column().Key("collapse").Style(s.Width(s.Fill), s.Padding(0, pageX), s.Overflow(s.Clip), s.NoShrink(true),
		s.Height(func() s.Length {
			if leaving() {
				return s.Px(0)
			}
			return s.Px(height)
		}),
		ui.Animate(&ui.Transition{Animation: motion("row-collapse").animation(), Height: true})).Children(func() {
		box := ui.Column().Key("card").Style(s.Width(s.Fill), s.Height(height), s.Overflow(s.Clip),
			s.Opacity(func() float32 {
				if leaving() {
					return 0
				}
				return 1
			}),
			ui.Animate(&ui.Transition{Animation: motion("row-fade-out").animation(), Opacity: true}))
		a.rounded(box, surface, radii...).Children(func() {
			var row ui.Element
			if r.DeleteID != "" {
				row = a.swipeRow(swipe{key: "swipe-" + r.Key, label: "刪除" + r.Title, icon: deleteIcon, danger: true, keepOpen: true, line: it.Line, height: height, act: func() {
					a.askDelete(r.DeleteID)
				}})
			} else {
				ui.Box().Key(r.Key).Style(s.Width(s.Fill), s.Height(height), s.Position(s.Relative), s.NoShrink(true)).Children(func() {
					row = ui.Row().Key("row")
					if it.Line > 0 {
						hairline(it.Line)
					}
				})
			}
			row.Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 16), s.Align(s.Center), s.Gap(12))
			if r.TxID != "" || r.Opening {
				row.Role(ui.RoleButton).Label(r.Title).Focusable().OnClick(func() {
					if a.openSwipe.Peek() != "" {
						a.openSwipe.Set("")
						return
					}
					if r.Opening {
						a.openOpening()
						return
					}
					a.entry.flyScope = it.Scope
					a.openRow(r, box.Bounds())
				})
			}
			row.Children(func() { a.txRowContent(r, it.Scope, it.Opened) })
		})
	})
}

func (a *app) openRow(r screen.HomeRow, from ui.Rect) {
	a.entry.from, a.entry.grow = from, !r.Transfer
	a.state.OpenTransaction(r.TxID)
	if a.state.Entry.Peek() == nil {
		a.entry.grow = false
	}
}

func (a *app) txRowContent(r screen.HomeRow, scope string, opened bool) {
	fly := func(part string) []s.Attr {
		if opened || r.TxID == "" || r.Transfer {
			return nil
		}
		return []s.Attr{flyFrom(scope, r.TxID, part, "page-into-row")}
	}
	note := func(text string) {
		if text != "" {
			ui.Text(text).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		}
	}
	icon, color := categoryIcon(r.Icon), a.swatch(r.Swatch)
	switch {
	case r.Opening:
		icon, color = flagIcon, a.color(func(r roles) s.Color { return r.TextMuted })
	case r.Transfer:
		icon, color = transferIcon, a.color(func(r roles) s.Color { return r.TextMuted })
	}
	ui.Icon(icon).Style(append([]s.Attr{s.FontSize(24), s.TextColor(color), s.NoShrink(true)}, fly("icon")...)...)
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text(r.Title).Style(append([]s.Attr{s.Shrink(1), s.MinWidth(0), s.FontSize(17), s.FontWeight(s.Medium), s.SingleLine(true)}, fly("title")...)...)
			if r.Recurring {
				ui.Icon(repeatIcon).Label("定期交易").Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			}
		})
		note(r.Detail)
	})
	ui.Column().Style(s.Align(s.End), s.NoShrink(true)).Children(func() {
		a.money(r.Amount, 17, fly("amount")...)
		note(r.HomeNote)
	})
}

func (a *app) askDelete(txID string) {
	a.home.deletingTx = txID
	a.home.askingTxDelete.Set(true)
}

func (a *app) keepTransaction() {
	a.home.askingTxDelete.Set(false)
	a.home.deletingTx = ""
	open := a.openSwipe.Peek()
	ui.Current().After(motion("dialog-into-control").duration, func() {
		if a.openSwipe.Peek() == open {
			a.openSwipe.Set("")
		}
	})
}

func (a *app) deleteTransaction() {
	a.home.askingTxDelete.Set(false)
	id := a.home.deletingTx
	a.home.deletingTx = ""
	sub, err := a.state.DeleteTransaction(id)
	if err != nil {
		a.openSwipe.Set("")
		a.platform.Haptic(HapticError)
		a.showError("沒有刪除：" + err.Error())
		return
	}
	a.platform.Haptic(HapticWarning)
	a.leaveThenWrite(id, sub, motion("dialog-into-control").duration)
}

func (a *app) leaveThenWrite(id string, sub screen.Submission, after time.Duration) {
	c := ui.Current()
	leave := motion("row-collapse")
	open := a.openSwipe.Peek()
	var pw *pendingWrite
	done := false
	commit := func() {
		if done {
			return
		}
		done = true
		if pw.cancel != nil {
			pw.cancel()
			pw.cancel = nil
		}
		a.removePending(pw)
		a.write(sub, "已刪除", func(error) {
			if a.home.leavingTx.Peek() == id {
				a.home.leavingTx.Set("")
			}
			if a.openSwipe.Peek() == open {
				a.openSwipe.Set("")
			}
		})
	}
	pw = &pendingWrite{flush: commit}
	a.addPending(pw)
	pw.cancel = c.After(after, func() {
		if done {
			return
		}
		a.home.leavingTx.Set(id)
		pw.cancel = c.After(leave.delay+leave.duration, commit)
	})
}

func loadingPulse() *ui.Animated {
	pulse := ui.NewAnimated(float32(1), ui.Animation{Duration: motion("loading").duration, Ease: motion("loading").ease(), NonMotion: true})
	ui.Watch(pulse.Settled, func(rest, _ bool) {
		if !rest {
			return
		}
		if pulse.Peek() > 0.7 {
			pulse.Set(0.45)
		} else {
			pulse.Set(1)
		}
	})
	pulse.Set(0.45)
	return pulse
}

func (a *app) bone(key string, w, h, radius float32, fill func(roles) s.Color, attrs ...s.Attr) {
	a.roundedBox(ui.Row().Key(key).Style(append([]s.Attr{s.Width(w), s.Height(h), s.NoShrink(true)}, attrs...)...), fill, nil, radius)
}

func (a *app) homeSkeleton() {
	pulse := loadingPulse()
	c := ui.Current()
	bone := a.bone
	ui.Column().Key("skeleton").Style(s.Width(s.Fill), s.Gap(24), s.Padding(4, 0, 0), ui.LiveOpacity(pulse)).Role(ui.RoleProgress).Label("載入中").Children(func() {
		ui.Box().Key("skeleton-summary").Style(s.Width(s.Fill), s.Height(summaryHeight), s.Position(s.Relative)).Children(func() {
			ui.Column().Style(s.Position(s.Absolute), s.Left(pageX), s.Top(0), s.Gap(6)).Children(func() {
				bone("e1", 36, 16, capsule, surface)
				bone("e2", 64, 16, capsule, surface)
			})
			ui.Column().Style(s.Position(s.Absolute), s.Right(pageX), s.Top(0), s.Gap(6), s.Align(s.End)).Children(func() {
				bone("i1", 36, 16, capsule, surface)
				bone("i2", 72, 16, capsule, surface)
			})
			bone("ring", ringSize, ringSize, circle, surface, s.Position(s.Absolute), s.Top(8),
				s.Left(func() s.Length { return s.Px((c.Size().Get().Width - ringSize) / 2) }))
		})
		for g, widths := range [][]float32{{120, 96, 140}, {108, 132}} {
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, pageX)).Children(func() {
				a.card(fmt.Sprint("skeleton-card-", g), func() {
					ui.Row().Style(s.Width(s.Fill), s.Height(tapTarget), s.Padding(0, 16), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
						bone("h1", 96, 16, capsule, raised)
						bone("h2", 48, 16, capsule, raised)
					})
					for i, w := range widths {
						ui.Row().Key(fmt.Sprint("bone-row-", i)).Style(s.Width(s.Fill), s.Height(listRow), s.Padding(0, 16), s.Align(s.Center), s.Gap(12)).Children(func() {
							bone("icon", 24, 24, 8, raised)
							ui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
								bone("t", w, 14, capsule, raised)
								bone("d", 64, 10, capsule, raised)
							})
							bone("amount", 56, 14, capsule, raised)
						})
					}
				})
			})
		}
	})
}

func (a *app) stretched(key func() int, fill func(roles) s.Color, radius float32) {
	c := ui.Current()
	on := ui.NewSignal(false)
	var cancel func()
	stop := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	}
	ind := motion("indicator")
	peak := ind.duration * 45 / 100
	ui.Watch(key, func(now, was int) {
		if now == was {
			return
		}
		stop()
		on.Set(true)
		cancel = c.After(peak, func() {
			cancel = nil
			on.Set(false)
		})
	})
	ui.OnCleanup(stop)
	scale := func(squashed float32) func() float32 {
		return func() float32 {
			if on.Get() {
				return squashed
			}
			return 1
		}
	}
	ui.Row().Key("stretch").Style(s.Width(s.Fill), s.Height(s.Fill), s.ScaleX(scale(1.22)), s.ScaleY(scale(0.85)),
		s.Background(a.color(fill)), s.Radius(radius),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: peak, Ease: ind.ease()}, Pose: true}))
}
