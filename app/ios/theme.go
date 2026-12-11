package main

import (
	"fmt"
	"math"
	"strings"

	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const smoothing = 0.6

type roles struct {
	Background, Surface, Raised, Border  s.Color
	Text, TextMuted, Accent, AccentText  s.Color
	Expense, Income, Danger, Quiet       s.Color
	PressedSurface, PressedRaised        s.Color
	PrimaryDisabled, PrimaryDisabledText s.Color
	Swatches                             [10]s.Color
}

type look struct {
	light, dark roles
	mode        screen.AppearanceMode
}

func (l look) of(dark bool) roles {
	if dark {
		return l.dark
	}
	return l.light
}

func rolesOf(t screen.Theme) roles {
	c := func(key string) s.Color { return s.Hex(t.Colors[key]) }
	d := screen.DeriveColors(t)
	r := roles{
		Background: c("background"), Surface: c("surface"), Raised: s.Hex(d.Raised), Border: c("border"),
		Text: c("text"), TextMuted: c("text-muted"), Accent: c("accent"), AccentText: c("accent-text"),
		Expense: c("expense"), Income: c("income"), Danger: c("danger"), Quiet: s.Hex(d.Quiet),
		PressedSurface: s.Hex(d.PressedSurface), PressedRaised: s.Hex(d.PressedRaised),
		PrimaryDisabled: s.Hex(d.ButtonPrimaryDisabled), PrimaryDisabledText: s.Hex(d.ButtonPrimaryDisText),
	}
	for i, hex := range t.Swatches {
		r.Swatches[i] = s.Hex(hex)
	}
	return r
}

func lookOf(store screen.ThemeStore) look {
	return look{light: rolesOf(store.Active(false)), dark: rolesOf(store.Active(true)), mode: store.Appearance}
}

func uiTheme(r roles, dark bool) *ui.Theme {
	base := ui.LightTheme()
	if dark {
		base = ui.DarkTheme()
	}
	t := *base
	t.Dark = dark
	t.DisableAutoDimming = true
	t.Background, t.Surface, t.Border = r.Background, r.Surface, r.Border
	t.SurfaceHover, t.SurfacePressed = r.PressedSurface, r.PressedSurface
	t.Text, t.TextMuted = r.Text, r.TextMuted
	t.Accent, t.AccentText = r.Accent, r.AccentText
	t.AccentHover, t.AccentPressed, t.InactiveAccent = r.Accent, r.Accent, r.Accent
	t.Danger, t.Success = r.Danger, r.Income
	t.Focus, t.FocusRingWidth = r.Accent, 2
	return &t
}

func applyLook(c *ui.Context, l look) {
	light, dark := uiTheme(l.light, false), uiTheme(l.dark, true)
	switch l.mode {
	case screen.AppearanceLight:
		c.SetTheme(light)
	case screen.AppearanceDark:
		c.SetTheme(dark)
	default:
		c.SetTheme(nil)
		c.SetThemes(light, dark)
	}
}

func (a *app) color(pick func(roles) s.Color) func() s.Color {
	c := ui.Current()
	return func() s.Color { return pick(a.look.Get().of(c.Theme().Dark)) }
}

func (a *app) swatch(n int) func() s.Color {
	return a.color(func(r roles) s.Color {
		if n >= 1 && n <= len(r.Swatches) {
			return r.Swatches[n-1]
		}
		return r.Text
	})
}

func smoothPath(r ui.Rect, radii [4]float32) *ui.Path {
	return ui.MustParsePath(smoothPathData(r, radii))
}

func smoothPathData(r ui.Rect, radii [4]float32) string {
	w, h := float64(r.W), float64(r.H)
	budget := min(w, h) / 2
	type corner struct{ a, b, c, d, p, arc, radius float64 }
	corners := [4]corner{}
	for i, rad := range radii {
		radius := min(float64(rad), budget)
		if radius <= 0 {
			continue
		}
		sm := max(0, min(smoothing, budget/radius-1))
		p := min((1+sm)*radius, budget)
		arcMeasure := 90 * (1 - sm)
		arc := math.Sin(rad2(arcMeasure/2)) * radius * math.Sqrt2
		alpha := (90 - arcMeasure) / 2
		p3p4 := radius * math.Tan(rad2(alpha/2))
		beta := 45 * sm
		c := p3p4 * math.Cos(rad2(beta))
		d := c * math.Tan(rad2(beta))
		b := (p - arc - c - d) / 3
		corners[i] = corner{a: 2 * b, b: b, c: c, d: d, p: p, arc: arc, radius: radius}
	}
	tl, tr, br, bl := corners[0], corners[1], corners[2], corners[3]
	var sb strings.Builder
	f := func(format string, args ...any) { fmt.Fprintf(&sb, format, args...) }
	arc := func(k corner, dx, dy float64) {
		if k.radius > 0 {
			f("a %g %g 0 0 1 %g %g ", k.radius, k.radius, dx*k.arc, dy*k.arc)
		}
	}
	f("M %g %g ", w-tr.p, 0.0)
	if tr.radius > 0 {
		f("c %g 0 %g 0 %g %g ", tr.a, tr.a+tr.b, tr.a+tr.b+tr.c, tr.d)
		arc(tr, 1, 1)
		f("c %g %g %g %g %g %g ", tr.d, tr.c, tr.d, tr.b+tr.c, tr.d, tr.a+tr.b+tr.c)
	}
	f("L %g %g ", w, h-br.p)
	if br.radius > 0 {
		f("c 0 %g 0 %g %g %g ", br.a, br.a+br.b, -br.d, br.a+br.b+br.c)
		arc(br, -1, 1)
		f("c %g %g %g %g %g %g ", -br.c, br.d, -(br.b + br.c), br.d, -(br.a + br.b + br.c), br.d)
	}
	f("L %g %g ", bl.p, h)
	if bl.radius > 0 {
		f("c %g 0 %g 0 %g %g ", -bl.a, -(bl.a + bl.b), -(bl.a + bl.b + bl.c), -bl.d)
		arc(bl, -1, -1)
		f("c %g %g %g %g %g %g ", -bl.d, -bl.c, -bl.d, -(bl.b + bl.c), -bl.d, -(bl.a + bl.b + bl.c))
	}
	f("L 0 %g ", tl.p)
	if tl.radius > 0 {
		f("c 0 %g 0 %g %g %g ", -tl.a, -(tl.a + tl.b), tl.d, -(tl.a + tl.b + tl.c))
		arc(tl, 1, -1)
		f("c %g %g %g %g %g %g ", tl.c, -tl.d, tl.b+tl.c, -tl.d, tl.a+tl.b+tl.c, -tl.d)
	}
	sb.WriteString("Z")
	return sb.String()
}

func rad2(deg float64) float64 { return deg * math.Pi / 180 }

func cornersOf(radii []float32) [4]float32 {
	switch len(radii) {
	case 0:
		return [4]float32{}
	case 4:
		return [4]float32{radii[0], radii[1], radii[2], radii[3]}
	}
	r := radii[0]
	return [4]float32{r, r, r, r}
}

type ringKind int

const (
	ringNone ringKind = iota
	ringAccent
	ringDanger
	ringText
)

type boxPaint struct {
	fill s.Color
	ring ringKind
}

func radiusIn(radius float32, r ui.Rect) float32 {
	if radius < 0 {
		return min(r.W, r.H) * -radius / 100
	}
	return radius
}

func (a *app) smoothBox(el ui.Element, fill func(roles) s.Color, ring func() ringKind, radius float32, ringWidth ...float32) ui.Element {
	width := float32(2)
	if len(ringWidth) > 0 {
		width = ringWidth[0]
	}
	c := ui.Current()
	color := ui.AnimateColorTo(func() s.Color { return fill(a.look.Get().of(c.Theme().Dark)) }, motion("selection").animation())
	paint := func() boxPaint {
		p := boxPaint{fill: color.Get()}
		if ring != nil {
			p.ring = ring()
		}
		return p
	}
	ui.Watch(paint, func(_, _ boxPaint) { el.Repaint() })
	return el.Draw(func(p *ui.Painter, r ui.Rect) {
		colors := a.look.Peek().of(p.Theme().Dark)
		now := ui.Untrack(paint)
		radius := radiusIn(radius, r)
		corners := cornersOf([]float32{radius})
		p.Transform(ui.Translation(r.X, r.Y), func() {
			p.FillPath(smoothPath(ui.Rect{W: r.W, H: r.H}, corners), now.fill)
			color, ok := map[ringKind]s.Color{ringAccent: colors.Accent, ringDanger: colors.Danger, ringText: colors.Text}[now.ring]
			if !ok {
				return
			}
			half := width / 2
			inset := cornersOf([]float32{radius - half})
			p.Transform(ui.Translation(half, half), func() {
				p.StrokePath(smoothPath(ui.Rect{W: r.W - width, H: r.H - width}, inset), width, color)
			})
		})
	})
}

func (a *app) cornerMask(el ui.Element, behind func(roles) s.Color, radius float32) ui.Element {
	corners := cornersOf([]float32{radius})
	ui.Watch(a.look.Get, func(_, _ look) { el.Repaint() })
	return el.DrawOver(func(p *ui.Painter, r ui.Rect) {
		color := behind(a.look.Peek().of(p.Theme().Dark))
		p.Transform(ui.Translation(r.X, r.Y), func() {
			frame := fmt.Sprintf("M 0 0 L %g 0 L %g %g L 0 %g Z ", r.W, r.W, r.H, r.H)
			shape := ui.MustParsePath(frame + smoothPathData(ui.Rect{W: r.W, H: r.H}, corners)).FillRule(ui.EvenOdd)
			p.FillPath(shape, color)
		})
	})
}

func (a *app) smoothFill(el ui.Element, pick func(roles) s.Color, radii ...float32) ui.Element {
	corners := cornersOf(radii)
	ui.Watch(a.look.Get, func(_, _ look) { el.Repaint() })
	return el.Draw(func(p *ui.Painter, r ui.Rect) {
		fill := pick(a.look.Peek().of(p.Theme().Dark))
		p.Transform(ui.Translation(r.X, r.Y), func() {
			p.FillPath(smoothPath(ui.Rect{W: r.W, H: r.H}, corners), fill)
		})
	})
}
