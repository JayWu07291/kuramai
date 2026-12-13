package main

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
)

const (
	barsPlot    = 176
	barsAxis    = 40
	lineWidth   = 330
	linePlot    = 190
	maxLineZoom = 8
	dimmed      = 0.35
)

func swatchOf(r roles, n int) s.Color {
	if n >= 1 && n <= len(r.Swatches) {
		return r.Swatches[n-1]
	}
	return r.Text
}

func (a *app) statsRing() {
	c := ui.Current()
	center := a.state.StatsCenter
	ui.Row().Key("ring-place").Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(20, 0, 0)).Children(func() {
		el := ui.Column().Key("stats-ring").Style(s.Width(ringSize), s.Height(ringSize), s.Justify(s.Center), s.Align(s.Center), s.Margin(14, 0, 0)).
			Role(ui.RoleImage).Label(func() string {
			var parts []string
			for _, sl := range a.state.StatsSlices() {
				parts = append(parts, sl.Name+" "+sl.Percent)
			}
			return a.state.StatsStepper().Label + kindTitleOf(a.state.StatsTab()) + "的主類別比例：" + strings.Join(parts, "、")
		})
		el.Draw(func(p *ui.Painter, box ui.Rect) {
			a.paintStatsRing(p, box, ui.Untrack(a.state.StatsSlices), ui.Untrack(a.state.StatsPicked))
		})
		ui.Effect(func() {
			a.state.StatsSlices()
			a.state.StatsPicked()
			a.look.Get()
			c.Theme()
			el.Repaint()
		})
		el.Children(func() {
			ui.Text(func() string { return center().Name }).Style(s.Height(18), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			ui.Text(func() string { return center().Amount }).Style(s.Height(34), s.Margin(4, 0, 0), s.FontSize(28), s.FontWeight(s.Bold), s.SingleLine(true))
			ui.Text(func() string { return center().Note }).Style(s.Height(18), s.Margin(4, 0, 0), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func kindTitleOf(tab string) string {
	switch tab {
	case "income":
		return "收入"
	case "balance":
		return "結餘"
	}
	return "支出"
}

func (a *app) paintStatsRing(p *ui.Painter, box ui.Rect, parts []screen.StatsSlice, picked string) {
	rl := ui.Untrack(a.look.Get).of(p.Theme().Dark)
	cx, cy := box.X+box.W/2, box.Y+box.H/2
	inner, outer := float32(ringRadius-ringBand/2), float32(ringRadius+ringBand/2)
	turn := 2 * math.Pi
	p.FillPath(chart.Sector(cx, cy, inner, outer, chart.Slice{Start: 0, End: turn}), rl.Surface)
	pad := ringPad
	if len(parts) < 2 {
		pad = 0
	}
	at := 0.0
	for _, sl := range parts {
		from, to := at, at+float64(sl.Share)
		at = to
		if to-from < 0.001 {
			continue
		}
		color := swatchOf(rl, sl.Swatch)
		if picked != "" && picked != sl.ID {
			color = color.Alpha(dimmed)
		}
		p.FillPath(chart.Sector(cx, cy, inner, outer, chart.Slice{Start: from * turn, End: to * turn, Pad: pad}), color)
	}
}

func barsTop(slices []screen.StatsSlice) float32 {
	top := float32(0)
	for _, sl := range slices {
		var share float32
		for _, part := range sl.Parts {
			share += part.Share
		}
		top = max(top, share*100)
	}
	return min(100, max(20, float32(math.Ceil(float64(top)/20)*20)))
}

func (a *app) statsBars() {
	callout := a.state.StatsCallout
	ui.Column().Key("stats-bars").Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, pageX)).Children(func() {
		ui.Row().Key("callout").Style(s.Width(s.Fill), s.Height(tapTarget), s.Padding(0, 52, 0, 0), s.Gap(8), s.Align(s.Center)).Role(ui.RoleStatus).Children(func() {
			ui.Text(func() string { return callout().Name }).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.SingleLine(true))
			ui.Text(func() string { return callout().Value }).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		ui.DynamicOn(func() string {
			return fmt.Sprint(a.state.StatsSlices())
		}, func(string) {
			all := ui.Untrack(a.state.StatsSlices)
			top := barsTop(all)
			gap := float32(20)
			if len(all) > 5 {
				gap = 12
			}
			ui.Box().Key("plot").Style(s.Width(s.Fill), s.Height(barsPlot), s.Margin(4, 0, 0), s.Position(s.Relative)).Children(func() {
				step := float32(20)
				if top <= 40 {
					step = 10
				}
				for v := float32(0); v <= top; v += step {
					y := barsPlot - v/top*barsPlot
					ui.Row().Style(s.Position(s.Absolute), s.Left(0), s.Right(barsAxis), s.Top(y), s.Height(1), s.Background(s.Palette.Border))
					ui.Text(strconv.Itoa(int(v))+"%").Style(s.Position(s.Absolute), s.Right(0), s.Top(y-7), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				}
				ui.Row().Key("bars").Style(s.Position(s.Absolute), s.Left(0), s.Right(barsAxis), s.Top(0), s.Height(barsPlot), s.Gap(gap), s.Align(s.End)).
					Role(ui.RoleGroup).Label(func() string {
					return a.state.StatsStepper().Label + kindTitleOf(a.state.StatsTab()) + "的主類別占比，依子類別分段，點一根看子類別"
				}).Children(func() {
					for _, sl := range all {
						a.statsBar(sl, top)
					}
				})
			})
			ui.Row().Key("ticks").Style(s.Width(s.Fill), s.Padding(0, barsAxis, 0, 0), s.Margin(6, 0, 0), s.Gap(gap)).Children(func() {
				for _, sl := range all {
					on := func() bool { return callout().ID == sl.ID }
					ui.Text(sl.Name).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextAlign(s.Center), s.FontSize(13), s.SingleLine(true),
						s.Dynamic(func() s.Attr {
							if on() {
								return s.Of(s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
							}
							return s.TextColor(s.Palette.TextMuted)
						}))
				}
			})
		})
	})
}

func (a *app) statsBar(sl screen.StatsSlice, top float32) {
	on := func() bool { return a.state.StatsCallout().ID == sl.ID }
	ui.Column().Key("bar-"+sl.ID).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(barsPlot), s.Justify(s.End),
		s.Opacity(func() float32 {
			if p := a.state.StatsPicked(); p != "" && !on() {
				return 0.4
			}
			return 1
		}), ui.Animate(&ui.Transition{Animation: motion("selection").animation(), Opacity: true})).
		Role(ui.RoleButton).Label(sl.Name + " " + sl.Percent + "，" + screen.FormatAmount(sl.Amount, rules.HomeCurrency)).Checked(on).Focusable().OnClick(func() {
		a.platform.Haptic(HapticSelection)
		a.state.PickStatsCategory(sl.ID)
	}).Children(func() {
		for i, part := range slices.Backward(sl.Parts) {
			h := max(1, part.Share*100/top*barsPlot)
			radii := []float32{0}
			if i == len(sl.Parts)-1 {
				radii = []float32{4, 4, 0, 0}
			}
			a.rounded(ui.Row().Key(part.ID).Style(s.Width(s.Fill), s.Height(h), s.NoShrink(true),
				ui.Animate(&ui.Transition{Animation: motion("indicator").animation(), Height: true}), s.Enter(s.Height(0))),
				func(r roles) s.Color { return swatchOf(r, part.Swatch) }, radii...)
		}
	})
}

type lineScale struct {
	lo, hi, step float64
}

var lineSteps = []float64{1000, 2000, 5000, 10000, 20000, 50000, 100000, 200000, 500000, 1000000}

func scaleOf(points []screen.LinePoint, zoom float64) lineScale {
	hi, lo := 1.0, 0.0
	for _, p := range points {
		hi = max(hi, dollars(p.Income), dollars(p.Expense), dollars(p.Net))
		lo = min(lo, dollars(p.Net))
	}
	hi, lo = hi/zoom, lo/zoom
	span := hi - lo
	step := lineSteps[len(lineSteps)-1]
	small := []float64{1, 2, 5, 10, 20, 50, 100, 200, 500}
	for _, st := range append(small, lineSteps...) {
		if span/st <= 5 {
			step = st
			break
		}
	}
	return lineScale{lo: math.Floor(lo/step) * step, hi: math.Ceil(hi/step) * step, step: step}
}

func dollars(amount int64) float64 { return float64(amount) / rules.AmountScale }

func (sc lineScale) y(v float64, h float32) float32 {
	span := sc.hi - sc.lo
	if span == 0 {
		span = 1
	}
	return h - float32((v-sc.lo)/span)*h
}

func shortDollars(v float64) string {
	a := math.Abs(v)
	sign := ""
	if v < 0 {
		sign = "-"
	}
	switch {
	case v == 0:
		return "0"
	case a >= 10000:
		return "$" + sign + strconv.FormatFloat(math.Round(a/1000)/10, 'f', -1, 64) + " 萬"
	case a >= 1000:
		return "$" + sign + strconv.FormatFloat(math.Round(a/100)/10, 'f', -1, 64) + "k"
	}
	return "$" + sign + strconv.FormatFloat(math.Round(a), 'f', -1, 64)
}

func lineTicks(l screen.StatsLine) []struct {
	i     int
	label string
} {
	var out []struct {
		i     int
		label string
	}
	n := len(l.Points)
	for i, p := range l.Points {
		switch {
		case l.Daily:
			d, _ := strconv.Atoi(p.Bucket[8:])
			if d == 1 || d == 8 || d == 15 || d == 22 || d == 29 {
				out = append(out, struct {
					i     int
					label string
				}{i, strconv.Itoa(d)})
			}
		case n > 12:
			if i == 0 || p.Bucket[5:7] == "01" {
				out = append(out, struct {
					i     int
					label string
				}{i, p.Bucket[:4]})
			}
		default:
			m, _ := strconv.Atoi(p.Bucket[5:7])
			label := strconv.Itoa(m)
			if n <= 6 {
				label += " 月"
			}
			out = append(out, struct {
				i     int
				label string
			}{i, label})
		}
	}
	return out
}

func lineX(i, n int) float32 {
	if n <= 1 {
		return lineWidth / 2
	}
	return float32(i) / float32(n-1) * lineWidth
}

func (a *app) statsLine() {
	c := ui.Current()
	zoom := ui.NewSignal(1.0)
	line := a.state.StatsLine
	scale := func() lineScale { return scaleOf(line().Points, zoom.Get()) }
	ui.Column().Key("stats-line").Style(s.Width(s.Fill), s.Height(statsLineHeight), s.Padding(0, pageX), s.Margin(12, 0, 0), s.NoShrink(true)).Children(func() {
		ui.Row().Key("line-legend").Style(s.Height(22), s.Align(s.Center), s.Gap(16)).Children(func() {
			for _, it := range []struct {
				label string
				color func(roles) s.Color
				on    bool
			}{
				{"收入", func(r roles) s.Color { return r.Income }, false},
				{"支出", func(r roles) s.Color { return r.Expense }, false},
				{"結餘", func(r roles) s.Color { return r.Text }, true},
			} {
				op := float32(0.8)
				if it.on {
					op = 1
				}
				ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Opacity(op)).Children(func() {
					ui.Row().Style(s.Width(18), s.Gap(2), s.Align(s.Center)).Children(func() {
						dashes := 1
						if it.on {
							dashes = 3
						}
						for range dashes {
							a.roundedBox(ui.Row().Style(s.Grow(1), s.Basis(0), s.Height(3)), it.color, nil, capsule)
						}
					})
					ui.Text(it.label).Style(s.FontSize(13))
				})
			}
		})
		plot := ui.Box().Key("line-plot").Style(s.Width(s.Fill), s.Height(linePlot), s.Margin(10, 0, 0), s.Position(s.Relative)).
			Role(ui.RoleImage).Label(func() string {
			every := "每月"
			if line().Daily {
				every = "每天"
			}
			return a.state.StatsStepper().Label + every + "的收入、支出和結餘"
		}).OnPinch(func(pn ui.Pinch) {
			z := min(maxLineZoom, max(1, zoom.Peek()*float64(pn.Scale)))
			zoom.Set(z)
		})
		plot.Children(func() {
			ui.DynamicOn(func() lineScale { return scale() }, func(sc lineScale) {
				for v := sc.lo; v <= sc.hi+sc.step/2; v += sc.step {
					y := sc.y(v, linePlot)
					ui.Row().Style(s.Position(s.Absolute), s.Left(0), s.Width(lineWidth), s.Top(y), s.Height(1), s.Background(s.Palette.Border))
					ui.Text(shortDollars(v)).Style(s.Position(s.Absolute), s.Right(0), s.Top(y-7), s.FontSize(11), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
				}
			})
			canvas := ui.Box().Key("line-canvas").PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(lineWidth), s.Height(linePlot))
			canvas.Draw(func(p *ui.Painter, box ui.Rect) {
				a.paintLine(p, box, ui.Untrack(line), ui.Untrack(scale))
			})
			ui.Effect(func() {
				line()
				scale()
				a.look.Get()
				c.Theme()
				canvas.Repaint()
			})
		})
		ui.Box().Key("line-ticks").Style(s.Width(s.Fill), s.Height(16), s.Margin(4, 0, 0), s.Position(s.Relative)).Children(func() {
			ui.DynamicOn(func() string {
				l := line()
				return fmt.Sprint(len(l.Points), l.Daily, l.Points)
			}, func(string) {
				l := ui.Untrack(line)
				for _, t := range lineTicks(l) {
					x := lineX(t.i, len(l.Points))
					if !l.Daily && len(l.Points) <= 12 {
						x = max(0, x-8)
					}
					ui.Text(t.label).Style(s.Position(s.Absolute), s.Left(x), s.Top(0), s.FontSize(11), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
				}
			})
		})
	})
}

func (a *app) paintLine(p *ui.Painter, box ui.Rect, l screen.StatsLine, sc lineScale) {
	rl := ui.Untrack(a.look.Get).of(p.Theme().Dark)
	n := len(l.Points)
	if n == 0 {
		return
	}
	path := func(pick func(screen.LinePoint) int64) *ui.Path {
		out := &ui.Path{}
		for i, pt := range l.Points {
			x := box.X + lineX(i, n)
			y := box.Y + sc.y(dollars(pick(pt)), box.H)
			if i == 0 {
				out.MoveTo(x, y)
			} else {
				out.LineTo(x, y)
			}
		}
		return out.Join(ui.RoundJoin).Cap(ui.RoundCap)
	}
	p.Clip(ui.Rect{X: box.X - 2, Y: box.Y, W: box.W + 4, H: box.H}, 0, func() {
		p.StrokePath(path(func(pt screen.LinePoint) int64 { return pt.Income }), 1.5, rl.Income.Alpha(0.7))
		p.StrokePath(path(func(pt screen.LinePoint) int64 { return pt.Expense }), 1.5, rl.Expense.Alpha(0.7))
		p.StrokePath(path(func(pt screen.LinePoint) int64 { return pt.Net }).Dash(0, 5, 4), 2.5, rl.Text)
	})
}
